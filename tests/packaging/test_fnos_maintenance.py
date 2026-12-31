import importlib.util
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch


def load(name):
    spec = importlib.util.spec_from_file_location(name, Path(__file__).resolve().parents[2]/'packaging/fnos/scripts'/(name+'.py'))
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


watch = load('tunnel-watch')
online = load('online-upgrade')


class Maintenance(unittest.TestCase):
    def simulate(self, probes, identities=None, attempts=None):
        state = {'attempts': attempts or []}
        identity = ('container', 'start')
        with patch.object(watch, 'connector', side_effect=identities or [identity]*6), patch.object(watch, 'ready', side_effect=probes), patch.object(watch, 'persist') as save, patch.object(watch.time, 'sleep'), patch.object(watch.subprocess, 'run') as restart:
            for n in range(3):
                state = watch.tick(state, 10000+n*60)
            if restart.called:
                save.assert_called_once()
                restart.assert_called_once_with(['docker','restart','--time','10','container'], check=True, timeout=30, stdout=watch.subprocess.DEVNULL)
            return state['state'], restart.call_count

    def test_recovery(self):
        self.assertEqual(self.simulate([False]*4+[True]), ('recovered',1))
        self.assertEqual(self.simulate([False]*8), ('failed',1))

    def test_transient_and_manual_stop(self):
        self.assertEqual(self.simulate([False,True,False]), ('observing',0))
        self.assertEqual(self.simulate([False]*3+[True]), ('unknown',0))
        self.assertEqual(self.simulate([], [None]*3), ('paused',0))
        self.assertEqual(self.simulate([False]*4, [('container','start')]*3+[None]), ('unknown',0))
        self.assertEqual(self.simulate([False,False,None]), ('unknown',0))

    def test_rate_limit(self):
        self.assertEqual(self.simulate([False]*3, attempts=[9900]), ('limited',0))
        self.assertEqual(self.simulate([False]*3, attempts=[8000,9000]), ('limited',0))

    def test_guarded_update(self):
        self.assertGreater(online.version('v0.4.10'), online.version('v0.4.9'))
        with self.assertRaises(ValueError):
            online.version('v1.2.3/other')
        with tempfile.TemporaryDirectory() as tmp, patch.object(online,'fetch', side_effect=[b'bad',b'not a package']):
            with self.assertRaisesRegex(ValueError,'checksum'):
                online.package('v1.2.3',Path(tmp))
            self.assertEqual(list(Path(tmp).iterdir()), [])

    def test_backup_gate_and_post_install_verification(self):
        def inspect(*args):
            if args[0] == 'journalctl':
                return next(logs)
            if args[0] == 'systemctl':
                return 'active'
            if args[1:3] == ('image', 'inspect') and '-f' not in args:
                return online.json.dumps([{'Id':'target','Os':'linux','Architecture':'amd64','Config':{'Labels':{
                    'org.opencontainers.image.version':'0.4.7',
                    'org.opencontainers.image.source':'https://github.com/Tit1e/opensurge-fnos'}}}])
            if '{{.Config.Image}}' in args:
                return online.IMAGE + ':v0.4.6'
            return 'target'

        for backup in [False, True]:
            logs = iter(['READY '+'a'*64 if backup else 'FAILED', 'upgrade DNS/TUN OK; proxy: True'])
            with patch.object(online,'Diagnostics') as diagnostic, patch.object(online, 'CENTER_LOG', Path('/nonexistent/test-info.log')), \
                    patch.object(online.os,'geteuid',return_value=0), patch.object(online.os,'uname') as host, \
                    patch.object(online,'read',side_effect=inspect), patch.object(online,'installed',return_value=True), \
                    patch.object(online,'package',side_effect=['old.fpk','new.fpk']), patch('builtins.input',return_value='v0.4.7'), \
                    patch.object(online.subprocess,'run') as run:
                diagnostic.return_value.unit = 'opensurge-upgrade-test'
                host.return_value.machine='x86_64'
                run.return_value = online.subprocess.CompletedProcess([], 0, b'Application [opensurge] is installed.', b'')
                if backup:
                    online.upgrade('v0.4.7')
                else:
                    with self.assertRaisesRegex(RuntimeError,'backup failed'):
                        online.upgrade('v0.4.7')
                calls = [call.args[0] for call in run.call_args_list]
                self.assertEqual(calls[1][0], 'systemd-run')
                self.assertEqual(calls[2:], [['appcenter-cli','install-fpk','new.fpk']] if backup else [])


class UpgradeDiagnostics(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.root = Path(directory.name).resolve()
        self.info = self.root / 'info.log'
        self.info.write_text('msg="upgrade app" appName=opensurge class=upgrade version=0.4.7\n')
        paths = patch.multiple(online, LOG_DIR=self.root/'log', CENTER_LOG=self.info)
        paths.start()
        self.addCleanup(paths.stop)
        self.diag = online.Diagnostics()

    def rows(self):
        raw = self.diag.path.read_text()
        self.assertNotIn('sensitive-sample', raw)
        return [online.json.loads(line) for line in raw.splitlines()]

    def test_zero_exit_without_task_and_later_manual_install(self):
        proc = online.subprocess.CompletedProcess([], 0, b'Application [opensurge] is installed.',
                                                b'https://sensitive-sample error code 123\n')
        with patch.object(online.subprocess, 'run', return_value=proc):
            events = online.install_package('app.fpk', 'v0.4.7', self.diag)
        start, end, center = self.rows()
        self.assertEqual(start['event'], 'cli_start')
        self.assertEqual(end['returncode'], 0)
        self.assertGreaterEqual(end['duration_ms'], 0)
        self.assertEqual(end['stdout']['hints'], ['already_installed'])
        self.assertEqual(end['stderr']['error_codes'], ['123'])
        self.assertEqual(center['evidence'], 'not_seen')
        self.assertEqual(self.diag.path.stat().st_mode & 0o777, 0o600)
        self.assertEqual(self.diag.path.parent.stat().st_mode & 0o777, 0o700)
        with self.info.open('a') as f:
            f.write('msg="upgrade app" appName=other class=upgrade version=0.4.7\n')
            f.write('msg="upgrade app" appName=opensurge class=upgrade version=0.4.70\n')
            f.write('msg="upgrade app" appName=opensurge class=upgrade version=0.4.7\n')
            f.write('msg="manual package installation authorized" appName=opensurge class=upgrade '
                    'version=0.4.7 signatureStatus=unsigned fingerprint=sensitive-sample\n')
            f.write('msg=success appName=opensurge class=upgrade version=0.4.7')
        events.poll('monitor')
        self.assertEqual(len(self.rows()), 5)
        with self.info.open('a') as f:
            f.write('\n')
        events.poll('monitor')
        events.poll('monitor')
        self.assertEqual([r['kind'] for r in self.rows()[3:]], ['started','authorized','success'])
        self.assertTrue(all(r['phase']=='monitor' for r in self.rows()[3:]))

    def test_nonzero_and_timeout_are_diagnostic_only(self):
        self.info.unlink()
        proc = online.subprocess.CompletedProcess([], 7, b'', b'signature confirmation --env sensitive-sample')
        with patch.object(online.subprocess, 'run', return_value=proc):
            online.install_package('app.fpk', 'v0.4.7', self.diag)
        self.assertEqual(self.rows()[-2]['returncode'], 7)
        self.assertEqual(self.rows()[-2]['stderr']['hints'], ['signature','confirmation','wizard'])
        self.assertEqual(self.rows()[-1]['evidence'], 'unknown')
        timeout = online.subprocess.TimeoutExpired('test', 180, output=b'sensitive-sample', stderr=b'cancelled')
        with patch.object(online.subprocess, 'run', side_effect=timeout):
            online.install_package('app.fpk', 'v0.4.7', self.diag)
        self.assertEqual(self.rows()[-2]['outcome'], 'timeout')
        self.assertIsNone(self.rows()[-2]['returncode'])

    def test_log_rotation_and_unsafe_directory(self):
        events = online.CenterEvents('v0.4.7', self.diag)
        self.info.rename(self.root/'rotated')
        self.info.write_text('msg=success appName=opensurge class=upgrade version=0.4.7\n')
        events.poll('monitor')
        self.assertFalse(events.available)
        self.assertFalse(events.observed)
        self.assertEqual(self.rows()[-1]['event'], 'center_log_gap')
        online.LOG_DIR.chmod(0o755)
        self.assertTrue(online.Diagnostics().disabled)
