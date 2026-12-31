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
            with patch.object(online.os,'geteuid',return_value=0), patch.object(online.os,'uname') as host, \
                    patch.object(online,'read',side_effect=inspect), patch.object(online,'installed',return_value=True), \
                    patch.object(online,'package',side_effect=['old.fpk','new.fpk']), patch('builtins.input',return_value='v0.4.7'), \
                    patch.object(online.subprocess,'run') as run:
                host.return_value.machine='x86_64'
                if backup:
                    online.upgrade('v0.4.7')
                else:
                    with self.assertRaisesRegex(RuntimeError,'backup failed'):
                        online.upgrade('v0.4.7')
                calls = [call.args[0] for call in run.call_args_list]
                self.assertEqual(calls[1][0], 'systemd-run')
                self.assertEqual(calls[2:], [['appcenter-cli','install-fpk','new.fpk']] if backup else [])
