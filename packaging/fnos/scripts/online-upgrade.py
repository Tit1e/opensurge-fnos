"""管理员从 NAS 终端启动。只处理固定仓库的更新，不监听网络或接收 Web 命令。"""
import hashlib
import io
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tarfile
import tempfile
import time
import urllib.request
import uuid
from urllib.parse import urlsplit

IMAGE = 'ghcr.io/tit1e/opensurge-fnos'
BASE = 'https://github.com/Tit1e/opensurge-fnos/releases/download/'
GUARD = '/usr/local/sbin/opensurge-upgrade-guard'


def version(tag):
    if not re.fullmatch(r'v(0|[1-9][0-9]{0,8})(\.(0|[1-9][0-9]{0,8})){2}', tag):
        raise ValueError('invalid stable tag')
    return tuple(map(int, tag[1:].split('.')))


class Assets(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        target = urlsplit(newurl)
        if not req.full_url.startswith(BASE) or target.scheme != 'https' or target.netloc != 'release-assets.githubusercontent.com':
            raise ValueError('unexpected asset redirect')
        return super().redirect_request(req, fp, code, msg, headers, newurl)


def fetch(tag, name, limit):
    client = urllib.request.build_opener(urllib.request.ProxyHandler({}), Assets())
    with client.open(BASE + tag + '/' + name, timeout=25) as response:
        data = response.read(limit + 1)
        if response.status != 200 or not 0 < len(data) <= limit:
            raise ValueError('invalid download')
        return data


def package(tag, directory):
    version(tag)
    name = 'opensurge_' + tag[1:] + '_x86.fpk'
    entries = [line.split() for line in fetch(tag, 'SHA256SUMS', 4096).decode().splitlines()]
    data = fetch(tag, name, 16 << 20)
    if [row for row in entries if row[1:] == [name]] != [[hashlib.sha256(data).hexdigest(), name]]:
        raise ValueError('checksum mismatch')
    with tarfile.open(fileobj=io.BytesIO(data), mode='r:gz') as archive:
        manifest = archive.extractfile('manifest').read(8192).decode()
        for key, expected in [('appname', 'opensurge'), ('version', tag[1:]), ('platform', 'x86')]:
            if re.findall(rf'^{key}[ \t]*=[ \t]*(\S+)', manifest, re.M) != [expected]:
                raise ValueError('manifest mismatch')
    path = directory / name
    path.write_bytes(data)
    return path


def read(*args):
    return subprocess.check_output(args, timeout=30, stderr=subprocess.DEVNULL).decode().strip()


def installed(tag):
    return any(re.search(r'\bopensurge\b', line) and tag[1:] in line.split() and 'running' in line.split()
               for line in read('appcenter-cli', 'list').splitlines())


def upgrade(tag):
    if os.geteuid() or os.uname().machine != 'x86_64':
        raise ValueError('requires the x86 fnOS administrator')
    os.umask(0o077)
    version(tag)
    current = read('docker', 'inspect', '-f', '{{.Config.Image}}', 'opensurge')
    old = current.split(':')[-1]
    if current != IMAGE + ':' + old or version(tag) <= version(old) or not installed(old):
        raise ValueError('expected a newer stable version and a matching installed app')
    target = IMAGE + ':' + tag
    with tempfile.TemporaryDirectory() as tmp:
        previous = package(old, Path(tmp))
        new = package(tag, Path(tmp))
        subprocess.run(['docker', 'pull', target], check=True, timeout=600)
        image = json.loads(read('docker', 'image', 'inspect', target))[0]
        labels = image['Config']['Labels']
        if image['Architecture'] != 'amd64' or image['Os'] != 'linux' or labels['org.opencontainers.image.version'] != tag[1:] or labels['org.opencontainers.image.source'].lower() != 'https://github.com/tit1e/opensurge-fnos':
            raise ValueError('unexpected image')
        if input(f'{old} → {tag}，将备份并短暂中断网络。输入目标标签确认升级：').strip() != tag:
            return
        # systemd 独立监护，即使 SSH 在网络切换期间断开也继续检查。
        unit = 'opensurge-upgrade-' + uuid.uuid4().hex
        subprocess.run(['systemd-run', '--unit=' + unit, '--property=UMask=0077', '--property=RuntimeMaxSec=1700',
                        '/usr/bin/python3', '-IBu', GUARD, str(previous), image['Id'], '--copy-to', '/vol1'], check=True)
        for _ in range(120):
            logs = read('journalctl', '-u', unit, '-o', 'cat', '--no-pager', '-n', '15')
            if re.search(r'^READY [0-9a-f]{64}$', logs, re.M) and read('systemctl', 'is-active', unit) == 'active':
                break
            if 'FAILED' in logs:
                raise RuntimeError('backup failed')
            time.sleep(2)
        else:
            raise RuntimeError('backup timeout')
        if read('docker', 'image', 'inspect', '-f', '{{.Id}}', target) != image['Id'] or not installed(old):
            raise RuntimeError('target or installed app changed')
        print('备份就绪。若系统拒绝命令行更新，请在 20 分钟内从应用中心手动安装同版 FPK。')
        subprocess.run(['appcenter-cli', 'install-fpk', str(new)], timeout=180, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        for _ in range(300):
            logs = read('journalctl', '-u', unit, '-o', 'cat', '--no-pager', '-n', '15')
            if 'rollback DNS/TUN OK' in logs or 'FAILED' in logs:
                raise RuntimeError('inspect upgrade guard and App Center')
            if 'upgrade DNS/TUN OK' in logs and installed(tag) and read('docker', 'inspect', '-f', '{{.Image}}', 'opensurge') == image['Id']:
                print('应用版本、镜像和 DNS/TUN 已核对。', '代理验证通过' if 'proxy: True' in logs else '请复查外网代理')
                return
            time.sleep(5)
        raise RuntimeError('upgrade not confirmed')


if __name__ == '__main__':
    if len(sys.argv) != 2:
        sys.exit('usage: opensurge-online-upgrade vX.Y.Z')
    try:
        upgrade(sys.argv[1])
    except Exception as exc:
        sys.exit('未确认升级成功，请核对应用中心及监护日志。' + type(exc).__name__)
