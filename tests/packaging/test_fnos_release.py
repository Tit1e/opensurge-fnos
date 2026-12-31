import importlib.util
import os
from pathlib import Path
import unittest
from unittest.mock import patch

spec = importlib.util.spec_from_file_location('release', Path(__file__).resolve().parents[2] / 'scripts/check-fnos-release.py')
release = importlib.util.module_from_spec(spec)
spec.loader.exec_module(release)


class ReleaseChecks(unittest.TestCase):
    def test_tag_must_match_manifest(self):
        with patch.dict(os.environ, GITHUB_REF_TYPE='branch'):
            value = release.version()
        with patch.dict(os.environ, GITHUB_REF_TYPE='tag', GITHUB_REF_NAME='v' + value):
            self.assertEqual(release.version(), value)
        with patch.dict(os.environ, GITHUB_REF_TYPE='tag', GITHUB_REF_NAME='v' + value + '-rc.1'):
            with self.assertRaisesRegex(SystemExit, 'tag and manifest'):
                release.version()

    @patch.object(release, 'version', return_value='0.4.10')
    def test_numeric_order(self, _):
        release.check_order('')
        release.check_order('v0.4.9\nv0.4.11-rc.1')
        for existing in ['v0.4.10', 'v0.4.9\nv0.5.0', 'v1.0.0']:
            with self.subTest(existing=existing), self.assertRaisesRegex(SystemExit, 'newer'):
                release.check_order(existing)

    def test_duplicate_version(self):
        with self.assertRaisesRegex(SystemExit, 'duplicate'):
            release.field('version = 1.0.0\nversion = 2.0.0', 'version')
