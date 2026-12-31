#!/usr/bin/env python3
# SPDX-License-Identifier: MPL-2.0
"""Exercise release decisions locally. No GitHub writes, credentials or network."""
from contextlib import chdir
from hashlib import sha256
import json
import os
from pathlib import Path
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import patch
import zipfile

import publish
from package import build_version, release_tag

COMMIT = "1234abc" + "0" * 33
VERSION = Path("config/version").read_text().strip() + "+1234abc"


class ReleaseTest(unittest.TestCase):
    def setUp(self):
        env = patch.dict(os.environ, {
            "GITHUB_REPOSITORY": publish.REPO, "GITHUB_EVENT_NAME": "push",
            "GITHUB_REF": "refs/heads/master", "GITHUB_SHA": COMMIT,
            "TV_SHUTTLE_UPDATE_PUBKEY": "", "VERSION": "", "REVISION": COMMIT,
        })
        env.start()
        self.addCleanup(env.stop)

    def test_master(self):
        self.assertEqual(build_version(), VERSION)
        self.assertEqual(publish.preflight(VERSION), "latest")
        with self.assertRaises(SystemExit):
            publish.preflight("v1.2.3")
        os.environ["TV_SHUTTLE_UPDATE_PUBKEY"] = "01" * 32
        with self.assertRaises(SystemExit):
            publish.preflight(VERSION)

    def test_tags(self):
        for tag in ["v1.2.3", "v1.2.3-rc.1", "v1.2.3+build.4"]:
            os.environ.update(GITHUB_REF="refs/tags/" + tag, VERSION=tag)
            self.assertEqual(build_version(), tag)
            self.assertEqual(publish.preflight(tag), tag)
        for tag in ["v", "version", "v1.2.3/other", "v1.2.3\nx=y", "latest", "v1.2.3+"]:
            os.environ["GITHUB_REF"] = "refs/tags/" + tag
            with self.assertRaises(SystemExit):
                publish.preflight(tag)
        os.environ["GITHUB_REF"] = "refs/tags/v1.2.3"
        with self.assertRaises(SystemExit):
            publish.preflight("v1.2.4")

    def test_signing_protection(self):
        os.environ.update(GITHUB_REF="refs/tags/v1.2.3", GITHUB_REF_PROTECTED="false",
                          TV_SHUTTLE_UPDATE_PUBKEY="ab" * 32)
        with self.assertRaises(SystemExit):
            publish.preflight("v1.2.3")
        os.environ["GITHUB_REF_PROTECTED"] = "true"
        self.assertEqual(publish.preflight("v1.2.3"), "v1.2.3")
        os.environ["TV_SHUTTLE_UPDATE_PUBKEY"] = "bad"
        with self.assertRaises(SystemExit):
            publish.preflight("v1.2.3")

    def test_non_release(self):
        for event in ["workflow_dispatch", "pull_request"]:
            with patch.dict(os.environ, GITHUB_EVENT_NAME=event):
                self.assertIsNone(release_tag(VERSION))
                with self.assertRaises(SystemExit):
                    publish.preflight(VERSION)
        with patch.dict(os.environ, GITHUB_REPOSITORY="fork/tv-shuttle"):
            self.assertIsNone(release_tag(VERSION))
        with patch.dict(os.environ, GITHUB_REF="refs/heads/other"):
            with self.assertRaises(SystemExit):
                publish.preflight(VERSION)

    @patch("publish.gh")
    @patch("publish.check_output")
    @patch("publish.api")
    def test_rolling(self, api, pages, gh):
        def roll():
            publish.publish("latest", VERSION, COMMIT, False, ["pkg.zip"])

        api.return_value = {"object": {"sha": "newer"}}
        roll()
        gh.assert_not_called()
        api.side_effect = [{"object": {"sha": COMMIT}}, []]
        pages.return_value = b"[[]]"
        roll()
        self.assertEqual(gh.call_args.args[:5], ("release", "create", "latest", "--target", COMMIT))
        self.assertIn("--prerelease", gh.call_args.args)
        self.assertIn("--latest=false", gh.call_args.args)
        gh.reset_mock()
        pages.return_value = b'[[{"tag_name":"latest","prerelease":true,"draft":false}]]'
        api.side_effect = [{"object": {"sha": COMMIT}}]
        roll()
        move, upload, edit = [c.args for c in gh.call_args_list]
        self.assertEqual(upload[:4], ("release", "upload", "latest", "--clobber"))
        self.assertEqual(move[:4], ("api", "--method", "PATCH", f"repos/{publish.REPO}/git/refs/tags/latest"))
        self.assertIn("sha=" + COMMIT, move)
        self.assertEqual(edit[:3], ("release", "edit", "latest"))
        self.assertIn("--latest=false", edit)
        gh.reset_mock()
        pages.return_value = b'[[{"tag_name":"latest","prerelease":false,"draft":false}]]'
        api.side_effect = [{"object": {"sha": COMMIT}}]
        with self.assertRaises(SystemExit):
            roll()
        gh.assert_not_called()
        pages.return_value = b"[[]]"
        api.side_effect = [{"object": {"sha": COMMIT}}, [{"ref": "refs/tags/latest"}]]
        with self.assertRaises(SystemExit):
            roll()
        gh.assert_not_called()

    @patch("publish.gh")
    @patch("publish.api")
    def test_version_release_is_create_only(self, api, gh):
        commit = {"object": {"sha": COMMIT, "type": "commit"}}
        api.side_effect = [commit, {"object": {"type": "tag", "sha": "annotated"}}, commit]
        for tag in ["v1.2.3", "v1.2.3-rc.1"]:
            publish.publish(tag, tag, COMMIT, True, ["pkg.zip", "pkg.zip.sig"])
            args = gh.call_args.args
            self.assertEqual(args[:4], ("release", "create", tag, "--verify-tag"))
            self.assertEqual("--prerelease" in args, "-rc" in tag)
            self.assertNotIn("--clobber", args)
        api.assert_called_with("git/tags/annotated")

    @patch("publish.gh")
    @patch("publish.api")
    def test_moved_tag(self, api, gh):
        api.return_value = {"object": {"sha": "newer", "type": "commit"}}
        with self.assertRaises(SystemExit):
            publish.publish("v1.2.3", "v1.2.3", COMMIT, True, ["pkg.zip", "pkg.zip.sig"])
        gh.assert_not_called()

    def test_ui_source_notices_match_lockfile(self):
        """Detect a helper upgrade without its corresponding source and notice."""
        pins = json.loads(Path("scripts/ui-sources.json").read_text(encoding="utf-8"))
        packages = json.loads(Path("ui/package-lock.json").read_text(encoding="utf-8"))["packages"]
        notices = Path("LICENSES/UI.txt").read_text(encoding="utf-8")
        for name in pins["helpers"]:
            with self.subTest(helper=name):
                version = packages["node_modules/" + name]["version"]
                package = f"{name}@{version}"
                revision = pins["revisions"][package]
                self.assertRegex(revision, r"^[\w.-]+/[\w.-]+@[0-9a-f]{40}$")
                self.assertRegex(pins["sha256"][revision], r"^[0-9a-f]{64}$")
                self.assertIn(f"\n{package} — ", notices)

    def test_package_verification(self):
        with TemporaryDirectory() as tmp, chdir(tmp):
            Path("build").mkdir()
            Path("updater").mkdir()
            Path("updater/platforms.txt").write_text("linux-amd64\n")
            Path(publish.SOURCE).write_bytes(b"source")
            digest = sha256(b"source").hexdigest()
            Path(publish.SOURCE + ".sha256").write_text(digest + "  tv-shuttle-source.tar.gz\n")
            name = "build/tv-shuttle-linux-amd64.zip"
            with zipfile.ZipFile(name, "w") as archive:
                archive.writestr("RELEASE", "linux-amd64 v1.2.3\n")
                archive.writestr("SOURCE.md", digest)
            Path(name + ".dgst").write_text("SHA2-256= " + sha256(Path(name).read_bytes()).hexdigest())
            self.assertIn(name, publish.verified_assets("v1.2.3", False))
            with self.assertRaises(SystemExit):
                publish.verified_assets("v1.2.3", True)
            with self.assertRaises(SystemExit):
                publish.verified_assets("v1.2.4", False)
            Path(name).write_bytes(b"tampered")
            with self.assertRaises(SystemExit):
                publish.verified_assets("v1.2.3", False)


if __name__ == "__main__":
    unittest.main()
