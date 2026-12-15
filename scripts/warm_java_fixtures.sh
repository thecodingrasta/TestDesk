#!/usr/bin/env bash
# Downloads the dependencies of the Maven and Gradle corpus projects before the Go tests run, and
# retries when Maven Central refuses a download.
#
# Shared CI runners fetch from Maven Central without credentials, and it answers HTTP 429 (too many
# requests) when a runner's address is busy. The corpus tests would then fail on a network error and
# not on anything TestDesk did. Each project is built once here, in a throwaway copy, so the
# dependencies are in the local Maven and Gradle caches (~/.m2, ~/.gradle) when the real tests start,
# and the fixtures in the repository stay free of build output.
#
# Only a download problem is retried. A failing test is expected: the corpus fails one test on purpose.
#
#   bash scripts/warm_java_fixtures.sh
#
# WARM_ATTEMPTS (default 5) and WARM_PAUSE (seconds before the first retry, default 20, doubling) tune the retries.

set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
attempts="${WARM_ATTEMPTS:-5}"
pause="${WARM_PAUSE:-20}"
corpus="$root/internal/manager/testdata/corpus"
scratch="$(mktemp -d)"
trap 'rm -rf "$scratch"' EXIT

# Output that means a dependency could not be fetched, as opposed to a test or compile failure.
download_problem='Could not (resolve|GET|get resource|transfer|find)|HTTP Status: |Received status code|Too Many Requests|Connection (reset|timed out|refused)|Read timed out|Transfer failed|Unknown host|UnknownHostException'

# warm <name> <fixture directory> <expected output> <command...>: runs the command in a copy of the
# fixture. The expected text must appear in the output. It proves the build ran its tests, so a tool that
# is missing or cannot start is reported and not mistaken for a successful download.
warm() {
  local name="$1" fixture="$2" expected="$3"
  shift 3
  local attempt=1 wait="$pause" work output
  while :; do
    work="$scratch/$name-$attempt"
    mkdir -p "$work"
    cp -R "$fixture"/. "$work"
    # The exit status is ignored on purpose: the corpus has a failing test.
    output="$(cd "$work" && "$@" 2>&1)" || true
    if ! grep -E -q "$download_problem" <<<"$output"; then
      if grep -E -q "$expected" <<<"$output"; then
        echo "$name: dependencies are in the local cache"
        return 0
      fi
      echo "$name: the build did not run its tests, so nothing was downloaded. Output:" >&2
      tail -n 15 <<<"$output" >&2
      return 1
    fi
    if [ "$attempt" -ge "$attempts" ]; then
      echo "$name: dependencies could not be downloaded after $attempts attempts" >&2
      grep -E "$download_problem" <<<"$output" | head -n 8 >&2
      return 1
    fi
    echo "$name: a download failed (attempt $attempt of $attempts); trying again in ${wait}s"
    sleep "$wait"
    wait=$((wait * 2))
    attempt=$((attempt + 1))
  done
}

# Maven prints "Tests run:" and Gradle names the failing test task; both appear only once the dependencies resolved.
warm maven "$corpus/java-maven" "Tests run:" mvn -B -ntp test
warm gradle "$corpus/java-gradle" "tests completed|Task :test|> Task :test" gradle --no-daemon --console=plain --continue test
