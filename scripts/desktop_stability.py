#!/usr/bin/env python3
"""Stability check for one packaged desktop shared by many agents and projects.

Starts the packaged desktop in isolation, then connects several MCP clients at
once, each over its own authenticated session, as separate agents would. Every
agent runs every project, so several agents queue work on the same project at the
same time while other projects run alongside.

It fails when a call errors, a run does not pass, a project's result names another
project, a run is missing from or repeated in a project's history, a client with the
wrong token is admitted, or the desktop's memory, threads or handles keep growing
after the agents disconnect. It prints the desktop's own CPU, memory, thread and
handle figures, and call latencies, so a change that makes TestDesk heavier shows up.

    python scripts/desktop_stability.py <packaged executable> [--projects 6] [--agents 8] [--rounds 3]
"""

import argparse
import json
import os
from pathlib import Path
import re
import socket
import statistics
import subprocess
import sys
import tempfile
import threading
import time

sys.path.insert(0, str(Path(__file__).resolve().parent))
from desktop_smoke import Client, open_mcp  # noqa: E402  (shared protocol client)


def fixture(root, name):
    project = root / name
    project.mkdir()
    command = {'exe': sys.executable, 'args': ['-c', 'import time; time.sleep(0.05)'], 'timeoutSeconds': 30}
    config = {'version': 1, 'name': name, 'workspace': '.testdesk', 'providers': [{
        'id': 'stability', 'name': 'Stability', 'kind': 'custom', 'root': '.', 'enabled': True,
        'discover': {'parser': 'lines', 'command': {'exe': sys.executable,
            'args': ['-c', 'print("\\n".join(f"case{n}" for n in range(30)))'], 'timeoutSeconds': 10}},
        'run': {'all': command, 'test': command}, 'results': {'format': 'none'}}]}
    (project / 'testdesk.json').write_text(json.dumps(config), encoding='utf-8')
    return str(project)


def process_stats(pid):
    """Memory (MB), CPU seconds, threads and handles of a process, or None."""
    try:
        if os.name == 'nt':
            script = (f'$p = Get-Process -Id {pid}; '
                      f'"{{0}} {{1}} {{2}} {{3}}" -f $p.WorkingSet64, [math]::Round($p.CPU, 2), $p.Threads.Count, $p.HandleCount')
            out = subprocess.run(['powershell', '-NoProfile', '-Command', script], capture_output=True, text=True, timeout=30).stdout.split()
            return {'memoryMB': int(out[0]) / 2**20, 'cpuSeconds': float(out[1]), 'threads': int(out[2]), 'handles': int(out[3])}
        out = subprocess.run(['ps', '-o', 'rss=,nlwp=,time=', '-p', str(pid)], capture_output=True, text=True, timeout=30).stdout.split()
        if not out:
            return None
        h, m, s = (out[2].split(':') + ['0', '0'])[:3] if out[2].count(':') == 2 else ['0'] + out[2].split(':')
        return {'memoryMB': int(out[0]) / 1024, 'cpuSeconds': int(h) * 3600 + int(m) * 60 + float(s), 'threads': int(out[1]), 'handles': 0}
    except (OSError, ValueError, IndexError, subprocess.SubprocessError):
        return None


class Timed(Client):
    """A client that records how long each tool call takes."""
    samples = {}
    lock = threading.Lock()

    def tool(self, name, **arguments):
        started = time.perf_counter()
        try:
            return super().tool(name, **arguments)
        finally:
            with Timed.lock:
                Timed.samples.setdefault(name, []).append(time.perf_counter() - started)


def percentile(values, fraction):
    ordered = sorted(values)
    return ordered[int((len(ordered) - 1) * fraction)] if ordered else 0.0


def connect(lease, pid):
    session = open_mcp(lease, pid)
    if session is None:
        raise RuntimeError('the desktop refused an MCP session')
    return Timed(*session)


def reject_wrong_token(lease):
    """A client that does not hold the lease token must not be admitted."""
    data = json.loads(lease.read_text(encoding='utf-8'))
    host, port = data['address'].rsplit(':', 1)
    with socket.create_connection((host, int(port)), timeout=3) as connection:
        connection.settimeout(3)
        stream = connection.makefile('rwb', buffering=0)
        stream.write(b'not-the-token\n')
        try:
            answer = stream.readline(64)
        except OSError:
            answer = b''
        if answer == b'ok\n':
            raise RuntimeError('the desktop admitted a client with the wrong token')


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('executable')
    parser.add_argument('--projects', type=int, default=6)
    parser.add_argument('--agents', type=int, default=8)
    parser.add_argument('--rounds', type=int, default=3)
    args = parser.parse_args()
    executable = Path(args.executable).resolve(strict=True)

    with tempfile.TemporaryDirectory(prefix='testdesk-stability-') as directory:
        config_dir = Path(directory) / 'config'
        environment = os.environ.copy()
        environment['TESTDESK_CONFIG_HOME'] = str(config_dir)
        roots = [fixture(Path(directory), f'project{n:02d}') for n in range(args.projects)]
        lease = config_dir / 'TestDesk' / 'desktop-lifecycle.json'
        with tempfile.TemporaryFile(mode='w+b') as log:
            process = subprocess.Popen([str(executable), '--agent-start', '--project', roots[0]],
                                       stdin=subprocess.DEVNULL, stdout=log, stderr=subprocess.STDOUT, env=environment)
            try:
                deadline = time.monotonic() + 45
                setup = None
                while time.monotonic() < deadline and setup is None:
                    if process.poll() is not None:
                        raise RuntimeError(f'desktop exited before MCP readiness (exit {process.returncode})')
                    session = open_mcp(lease, process.pid)
                    setup = Timed(*session) if session else None
                    if setup is None:
                        time.sleep(0.2)
                if setup is None:
                    raise RuntimeError('the desktop did not expose an MCP session within 45 seconds')

                reject_wrong_token(lease)
                for root in roots[1:]:
                    setup.tool('testdesk_project_add', projectRoot=root, activate=False)
                for root in roots:
                    discovery = setup.tool('testdesk_discover', project=root)
                    if discovery.get('warning') or discovery['count'] != 30:
                        raise RuntimeError(f'discovery failed for {root}: {discovery}')
                setup.close()

                issued = {root: 0 for root in roots}
                errors = []
                guard = threading.Lock()

                def agent(index, rounds):
                    try:
                        client = connect(lease, process.pid)
                    except Exception as error:  # noqa: BLE001 - reported with the agent's number
                        with guard:
                            errors.append(f'agent {index}: {error}')
                        return
                    try:
                        for round_number in range(rounds):
                            for step in range(len(roots)):
                                root = roots[(index + round_number + step) % len(roots)]
                                run = client.tool('testdesk_run', project=root)
                                with guard:
                                    issued[root] += 1
                                waited = client.tool('testdesk_wait', project=root, timeoutMs=60000)
                                if not waited.get('idle'):
                                    raise RuntimeError(f'{root} was not idle after wait')
                                details = client.tool('testdesk_diagnostics', project=root, runId=run['runId'], maxBytes=2048)
                                if details['run']['status'] != 'passed':
                                    raise RuntimeError(f'{root} run {run["runId"]} ended {details["run"]["status"]}')
                                snapshot = client.tool('testdesk_snapshot', project=root)
                                if snapshot['project'] != Path(root).name:
                                    raise RuntimeError(f'a snapshot for {root} named {snapshot["project"]}')
                    except Exception as error:  # noqa: BLE001
                        with guard:
                            errors.append(f'agent {index}: {error}')
                    finally:
                        client.close()

                def phase(rounds, before):
                    started = time.perf_counter()
                    threads = [threading.Thread(target=agent, args=(n, rounds)) for n in range(args.agents)]
                    for thread in threads:
                        thread.start()
                    peak = before
                    while any(thread.is_alive() for thread in threads):
                        sample = process_stats(process.pid)
                        if sample and (peak is None or sample['memoryMB'] > peak['memoryMB']):
                            peak = sample
                        time.sleep(1)
                    for thread in threads:
                        thread.join()
                    if errors:
                        raise RuntimeError('; '.join(errors[:5]))
                    return time.perf_counter() - started, peak

                # One round first, so caches and pools reach their working size. Growth
                # is judged from there: a plateau is normal, steady growth is a leak.
                phase(1, None)
                Timed.samples.clear()
                time.sleep(2)
                before = process_stats(process.pid)
                issued_before = sum(issued.values())
                # Two halves, so growth can be told apart from settling: whatever the first
                # half added, the second half must not add again.
                first_half = max(1, args.rounds // 2)
                elapsed, peak = phase(first_half, before)
                time.sleep(2)
                midway = process_stats(process.pid)
                second_elapsed, second_peak = phase(max(1, args.rounds - first_half), midway)
                elapsed += second_elapsed
                if second_peak and (peak is None or second_peak['memoryMB'] > peak['memoryMB']):
                    peak = second_peak

                auditor = connect(lease, process.pid)
                recorded = 0
                for root in roots:
                    history = auditor.tool('testdesk_history', project=root, limit=500)
                    ids = set(re.findall(r'\d{8}T\d{6}\.\d+', json.dumps(history)))
                    if len(ids) != issued[root]:
                        raise RuntimeError(f'{root}: {len(ids)} runs recorded for {issued[root]} issued')
                    recorded += len(ids)
                auditor.close()

                time.sleep(3)
                after = process_stats(process.pid)
                print(f'{args.projects} projects x {args.agents} agents x {args.rounds} rounds: '
                      f'{sum(issued.values())} runs requested ({sum(issued.values()) - issued_before} measured), {recorded} recorded, {elapsed:.1f}s '
                      f'({(sum(issued.values()) - issued_before) / elapsed:.1f} runs/s)')
                for name in ('testdesk_run', 'testdesk_wait', 'testdesk_diagnostics', 'testdesk_snapshot'):
                    values = Timed.samples.get(name, [])
                    print(f'  {name:<22} calls={len(values):<5} p50={statistics.median(values) * 1000:7.1f}ms '
                          f'p95={percentile(values, .95) * 1000:7.1f}ms max={max(values) * 1000:7.1f}ms')
                if before and after:
                    print(f'  desktop memory {before["memoryMB"]:.0f} -> peak {peak["memoryMB"]:.0f} -> {after["memoryMB"]:.0f} MB; '
                          f'threads {before["threads"]} -> {after["threads"]}; handles {before["handles"]} -> {after["handles"]}; '
                          f'cpu {after["cpuSeconds"] - before["cpuSeconds"]:.1f}s')
                    if midway:
                        grew_mb = after['memoryMB'] - midway['memoryMB']
                        grew_threads = after['threads'] - midway['threads']
                        grew_handles = after['handles'] - midway['handles']
                        print(f'  second half added {grew_mb:+.0f} MB, {grew_threads:+d} threads, {grew_handles:+d} handles')
                        if grew_mb > 30:
                            raise RuntimeError('desktop memory kept growing while the agents worked')
                        if grew_threads > 6:
                            raise RuntimeError('desktop threads kept growing while the agents worked')
                        if grew_handles > 30:
                            raise RuntimeError('desktop handles kept growing while the agents worked')
                    if after['memoryMB'] > before['memoryMB'] + 100:
                        raise RuntimeError('desktop memory did not settle after the agents left')
                    if after['handles'] > before['handles'] + 200:
                        raise RuntimeError('desktop handles were not released after the agents left')
                print('Shared desktop passed the multi-project, multi-agent stability check.')
            except Exception:
                log.seek(0)
                output = log.read(8192).decode(errors='replace')
                if output:
                    print('Desktop output (first 8192 bytes):\n' + output, file=sys.stderr)
                raise
            finally:
                if process.poll() is None:
                    process.terminate()
                    try:
                        process.wait(timeout=5)
                    except subprocess.TimeoutExpired:
                        process.kill()
                        process.wait(timeout=5)


if __name__ == '__main__':
    main()
