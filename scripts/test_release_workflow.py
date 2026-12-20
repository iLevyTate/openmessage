"""Exercise the release workflow guards with synthetic GitHub events."""

import os
import re
import shutil
import subprocess
import tempfile
import textwrap
import unittest
from pathlib import Path


BASH = shutil.which("bash") or "bash"
WORKFLOW = (Path(__file__).resolve().parents[1] / ".github/workflows/release.yml").read_text("utf-8")


def shell_block(step):
    """Extract only the named multiline run block, without a YAML dependency."""
    body = WORKFLOW.split("      - name: " + step + "\n", 1)[1].split("        run: |\n", 1)[1]
    return textwrap.dedent(re.match(r"(?:          .*\n|\n)+", body).group())


class ReleaseWorkflowTest(unittest.TestCase):
    def check_tag(self, tag, *, event="workflow_dispatch", ref=None, deleted=False, valid=False):
        with tempfile.TemporaryDirectory() as tmp:
            result = subprocess.run(
                [BASH, "-e", "-c", shell_block("Require a version tag matching the event")],
                cwd=tmp,
                env=dict(os.environ, GITHUB_EVENT_NAME=event, GITHUB_REF_NAME=tag,
                         GITHUB_REF=ref or "refs/tags/" + tag, DELETED=str(deleted).lower(),
                         REQUESTED_TAG=tag if event == "workflow_dispatch" else "",
                         GITHUB_OUTPUT="outputs"),
                capture_output=True, text=True,
            )
            self.assertEqual(result.returncode == 0, valid, result.stdout + result.stderr)
            output = Path(tmp) / "outputs"
            if valid:
                self.assertEqual(output.read_text("utf-8"), f"tag={tag}\n")
            else:
                self.assertFalse(output.exists())

    def test_versions(self):
        for tag in ("v0.2.9", "v1.0.0-rc.1", "v12.34.56+build.07", "v2.0.0-2+test"):
            for event in ("push", "workflow_dispatch"):
                with self.subTest(tag=tag, event=event):
                    self.check_tag(tag, event=event, valid=True)

    def test_only_matching_tag_events(self):
        self.check_tag("v1.2.3", ref="refs/heads/main")
        self.check_tag("v1.2.3", ref="refs/tags/v1.2.4")
        self.check_tag("v1.2.3", event="push", ref="refs/heads/v1.2.3")
        self.check_tag("v1.2.3", event="push", deleted=True)
        self.check_tag("v1.2.3", event="pull_request")

    def test_reject_invalid_tags_without_output(self):
        for tag in ("", "1.2.3", "v1", "v01.2.3", "v1.2.3-01", "v1.2.3+",
                    "v1.2.3-rc..2", "v1.2.3+build.lock", "v1.2.3/rc",
                    "v1.2.3\nother=value", 'v1.2.3"extra', "v1.2.3;echo"):
            with self.subTest(tag=tag):
                self.check_tag(tag)

    def test_build_and_publish_require_the_original_commit(self):
        verify = shell_block("Verify tag still matches the event commit")
        # Synthetic Git responses only. Never create, fetch, or move a real tag.
        fake_git = r'''
            git() {
                case "$*" in
                    "rev-parse --verify abc^{commit}") echo abc ;;
                    "rev-parse --verify refs/tags/v1.2.3^{commit}") echo "$TAG_COMMIT" ;;
                    "rev-parse HEAD") echo "$HEAD_COMMIT" ;;
                    *) return 1 ;;
                esac
            }
        '''
        for tag, head in (("abc", "abc"), ("def", "abc"), ("abc", "def"), ("def", "def")):
            with self.subTest(tag=tag, head=head):
                result = subprocess.run(
                    [BASH, "-e", "-c", fake_git + verify],
                    env=dict(os.environ, GITHUB_SHA="abc", GITHUB_REF="refs/tags/v1.2.3",
                             TAG_COMMIT=tag, HEAD_COMMIT=head),
                )
                self.assertEqual(result.returncode == 0, tag == head == "abc")

    def test_workflow_policy(self):
        self.assertIn("\npermissions:\n  contents: read\n", WORKFLOW)
        self.assertEqual(WORKFLOW.count("contents: write"), 1)
        self.assertIn("permissions:\n      contents: write", WORKFLOW.split("\n  release:\n")[1])
        self.assertIn("needs: [validate-tag, build-cross-platform, build-macos-app]", WORKFLOW)
        self.assertEqual(WORKFLOW.count("needs: validate-tag"), 2)
        self.assertEqual(WORKFLOW.count("ref: ${{ github.ref }}"), 3)
        self.assertEqual(WORKFLOW.count("persist-credentials: false"), 3)
        self.assertEqual(WORKFLOW.count("Verify tag still matches the event commit"), 3)
        for action in re.findall(r"uses: (\S+)", WORKFLOW):
            self.assertRegex(action, r"@[\da-f]{40}$")
        for command in re.findall(r"^        run: (.*\n(?:          .*\n|\n)*)", WORKFLOW, re.M):
            self.assertNotIn("${{", command)
        self.assertIn('gh release create "$RELEASE_TAG" --verify-tag', WORKFLOW)
        self.assertNotIn("--clobber", WORKFLOW)
