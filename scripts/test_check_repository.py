"""Tests for the workflow check in check_repository.py."""
from pathlib import Path
import sys
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))

import check_repository


class FoldedRunTests(unittest.TestCase):
    def test_a_one_line_run_continued_by_indented_lines_is_reported(self):
        # The 1.5b ci.yml: the step ran `bash warm.sh npm install ... python ...` as one command,
        # and the provider fixtures were never prepared.
        text = (
            "    steps:\n"
            "      - name: Download\n"
            "        run: bash scripts/warm_java_fixtures.sh\n"
            "          npm install --global npm\n"
            "          python scripts/prepare_provider_tests.py\n"
            "      - name: Next\n"
            "        run: go test ./...\n"
        )
        self.assertEqual(check_repository.folded_run_lines(text), [3])

    def test_block_scalars_and_one_line_runs_followed_by_keys_pass(self):
        text = (
            "    steps:\n"
            "      - name: Block\n"
            "        run: |\n"
            "          npm install\n"
            "      - name: Folded\n"
            "        run: >\n"
            "          go test\n"
            "          ./...\n"
            "      - name: Single\n"
            "        run: go vet ./...\n"
            "        # a comment between keys\n"
            "        shell: bash\n"
            "      - run: echo last\n"
            "        env:\n"
            "          A: '1'\n"
            "      - run: echo end\n"
        )
        self.assertEqual(check_repository.folded_run_lines(text), [])

    def test_a_list_item_run_continued_by_deeper_lines_is_reported(self):
        text = "      - run: echo one\n          echo two\n"
        self.assertEqual(check_repository.folded_run_lines(text), [1])

    def test_the_repository_workflows_have_no_folded_runs(self):
        root = Path(__file__).resolve().parent.parent / '.github'
        for path in sorted(root.rglob('*.y*ml')):
            with self.subTest(path=path.name):
                self.assertEqual(check_repository.folded_run_lines(path.read_text(encoding='utf-8')), [])


if __name__ == '__main__':
    unittest.main()
