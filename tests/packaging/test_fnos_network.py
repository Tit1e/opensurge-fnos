"""运行真实 fnOS 回调，仅替换宿主目录和网络命令。FNOS_PACKAGE 可指定解包后的 FPK。"""
import os
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path

PACKAGE = Path(os.environ.get('FNOS_PACKAGE', Path(__file__).resolve().parents[2] / 'packaging/fnos/fnos'))


class NetworkCallbacks(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.cmd = self.root / 'cmd'
        shutil.copytree(PACKAGE / 'cmd', self.cmd)
        common = self.cmd / 'common'
        if 'TRIM_PKGETC' not in common.read_text():  # v0.3.10 固定路径，仅在旧包复现时重定向。
            common.write_text(common.read_text().replace('/var/apps/${TRIM_APPNAME}/etc', '${TRIM_PKGETC}'))
        self.config = self.root / 'config/config.yaml'
        self.config.parent.mkdir()
        self.network = self.root / '.network'
        self.variables = self.root / 'installer-variables'
        self.env = dict(PATH=f'{self.root}:/usr/bin:/bin', TRIM_APPNAME='opensurge', TRIM_PKGETC=str(self.root),
                        TRIM_PKGVAR=str(self.root), TRIM_PKG=str(self.root), TRIM_APPDEST=str(self.root / 'app'),
                        TRIM_TEMP_LOGFILE=str(self.root / 'log'), wizard_port='61767',
                        wizard_interface='eth0', wizard_lan_ip='192.168.1.20')
        self.mock('nmcli', '''case "$*" in *status*) echo enp3s0:ethernet:connected:physical;; esac''')
        self.mock('ip', '''case "$*" in
            *'addr show dev enp3s0'*) exit 0;;
            *'addr show'*) printf '%s\\n' '1: docker0 inet 172.17.0.1/16 scope global' '2: ovs0 inet 10.0.0.8/24 scope global' '3: lan2 inet 10.0.1.8/24 scope global';;
            *route*) echo 'default via 10.0.0.1 dev ovs0';;
        esac''')
        # macOS 自带的 sed -i 和飞牛 GNU sed 参数不同。
        self.mock('sed', '''if [ "$(uname)" = Darwin ] && [ "$1" = -i ]; then shift; exec /usr/bin/sed -i '' "$@"; fi
        exec /usr/bin/sed "$@"''')
        self.original = 'gateway:\n  interface: "ovs0" # LAN\n  upstream_interface: "ovs0"\n  lan_ip: "10.0.0.8"\ndns:\n  listen: "10.0.0.8"\n'
        self.config.write_text(self.original)
        self.save('ovs0', '10.0.0.8')

    def mock(self, name, script):
        path = self.root / name
        path.write_text('#!/bin/bash\n' + script + '\n')
        path.chmod(0o755)

    def save(self, iface, ip):
        text = f'wizard_interface={iface}\nwizard_lan_ip={ip}\n'
        self.network.write_text(text)
        self.variables.write_text('wizard_port=61767\n' + text)

    def run_hook(self, hook, ok=True):
        r = subprocess.run(['bash', str(self.cmd / (hook + '_callback'))], env=self.env, capture_output=True, text=True)
        self.assertEqual(r.returncode == 0, ok, r.stderr)

    def check_pair(self, iface='ovs0', ip='10.0.0.8'):
        text = f'wizard_interface={iface}\nwizard_lan_ip={ip}\n'
        self.assertEqual(self.network.read_text(), text)
        self.assertEqual(self.variables.read_text(), 'wizard_port=61767\n' + text)

    def test_upgrade_preserves_config_over_placeholders_and_stale_values(self):
        for iface in ('eth0', 'enp3s0'):
            self.save('enp3s0', '10.0.0.8')
            self.env['wizard_interface'] = iface
            self.run_hook('upgrade')
            self.check_pair()
            self.assertEqual(self.config.read_text(), self.original)

    def test_reinstall_and_port_only_keep_saved_pair(self):
        self.run_hook('install')
        self.check_pair()
        self.run_hook('config')
        self.check_pair()
        self.assertEqual(self.config.read_text(), self.original)

    def test_offline_real_placeholder_values(self):
        self.mock('ip', 'exit 1')
        self.config.write_text(self.original.replace('ovs0', 'eth0').replace('10.0.0.8', '192.168.1.20'))
        self.run_hook('upgrade')
        self.check_pair('eth0', '192.168.1.20')

    def test_fresh_install_and_explicit_config(self):
        template = self.root / 'app/docker/config.fnos.example.yaml'
        template.parent.mkdir(parents=True)
        template.write_text(self.original.replace('ovs0', 'eth0').replace('10.0.0.8', '192.168.1.20'))
        self.config.unlink()
        self.network.unlink()
        self.variables.unlink()
        self.run_hook('install')
        self.check_pair()
        self.assertIn('interface: "ovs0"', self.config.read_text())
        self.env.update(wizard_interface='lan2', wizard_lan_ip='10.0.1.8')
        self.run_hook('config')
        self.check_pair('lan2', '10.0.1.8')
        self.assertIn('listen: "10.0.1.8"', self.config.read_text())

    def test_mismatch_aborts_without_writes(self):
        self.env.update(wizard_interface='enp3s0', wizard_lan_ip='10.0.0.8')
        self.run_hook('config', ok=False)
        self.check_pair()
        self.assertEqual(self.config.read_text(), self.original)

    def test_port_only_without_network_fields(self):
        self.save('lan2', '10.0.1.8')
        del self.env['wizard_interface'], self.env['wizard_lan_ip']
        self.env['wizard_port'] = '61001'
        self.run_hook('config')
        self.assertEqual(self.config.read_text(), self.original)
        self.assertEqual(self.variables.read_text(), 'wizard_port=61001\nwizard_interface=ovs0\nwizard_lan_ip=10.0.0.8\n')
        self.env['wizard_port'] = '61767'
        self.run_hook('upgrade')
        self.assertEqual(self.variables.read_text(), 'wizard_port=61001\nwizard_interface=ovs0\nwizard_lan_ip=10.0.0.8\n')

    def test_ambiguous_first_install(self):
        self.config.unlink()
        self.mock('ip', "echo '1: lan0 inet 10.0.0.8/24 scope global'; echo '2: lan1 inet 10.0.1.8/24 scope global'")
        self.run_hook('install', ok=False)
        self.check_pair()
        self.assertFalse(self.config.exists())

    def test_ip_only_and_repeat_upgrade(self):
        self.env['wizard_lan_ip'] = '10.0.1.8'
        self.run_hook('config')
        self.check_pair('lan2', '10.0.1.8')
        self.env.update(wizard_lan_ip='192.168.1.20', wizard_interface='enp3s0')
        for _ in range(2):
            self.run_hook('upgrade')
            self.check_pair('lan2', '10.0.1.8')

    def test_package_cannot_read_root_config(self):
        self.config.chmod(0)
        try:
            if os.access(self.config, os.R_OK):
                self.skipTest('run as an unprivileged fnOS package account')
            self.run_hook('upgrade')
            self.check_pair()
            self.save('enp3s0', '10.0.0.8')
            self.run_hook('upgrade')
            self.check_pair()
            self.variables.write_text('wizard_interface=lan2\nwizard_lan_ip=10.0.1.8\n')
            self.run_hook('upgrade', ok=False)
        finally:
            self.config.chmod(0o600)
        self.assertEqual(self.config.read_text(), self.original)

    def test_unknown_config_preserves_files(self):
        self.config.write_text('gateway: {}\n')
        self.run_hook('upgrade', ok=False)
        self.check_pair()
        self.assertEqual(self.config.read_text(), 'gateway: {}\n')


if __name__ == '__main__':
    unittest.main()
