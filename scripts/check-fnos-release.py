"""核对 fnOS 发布物，只把本次构建的两个包和 Web 资源交给发布任务。"""
import hashlib
import io
import os
from pathlib import Path
import re
import shutil
import struct
import subprocess
import sys
import tarfile
import tempfile

ROOT = Path(__file__).resolve().parents[1]
PKG = ROOT / 'packaging/fnos'
IMAGE = 'ghcr.io/tit1e/opensurge-fnos'


def require(condition, message):
    if not condition:
        raise SystemExit(message)


def field(text, name):
    values = re.findall(rf'^{name}[ \t]*=[ \t]*(\S+)[ \t]*$', text, re.M)
    require(len(values) == 1, f'missing or duplicate field: {name}')
    return values[0]


def version():
    value = field((PKG / 'fnos/manifest').read_text(), 'version')
    require(re.fullmatch(r'(?:0|[1-9][0-9]*)(?:\.(?:0|[1-9][0-9]*)){2}', value), 'expected X.Y.Z')
    tag = 'v' + value
    if os.environ.get('GITHUB_REF_TYPE') == 'tag':
        require(os.environ['GITHUB_REF_NAME'] == tag, 'tag and manifest disagree')
    require(f'VERSION ?= {tag}' in (ROOT / 'Makefile').read_text().splitlines(), 'Makefile version mismatch')
    require(f'{IMAGE}:{tag}}}' in (ROOT / 'docker-compose.yml').read_text(), 'Compose version mismatch')
    require(f"|| '{tag}'" in (ROOT / 'web/vite.config.ts').read_text(), 'Web version mismatch')
    require(f'const fnosVersion = "{tag}"' in (ROOT / 'internal/controlapi/fnos_updates.go').read_text().splitlines(), 'Control version mismatch')
    return value


def check_package(file, arch, value):
    with tarfile.open(file, 'r:gz') as package:
        manifest = package.extractfile('manifest').read().decode()
        app = package.extractfile('app.tgz').read()
        for key, expected in [('appname', 'opensurge'), ('version', value), ('platform', arch),
                              ('checksum', hashlib.md5(app).hexdigest())]:
            require(field(manifest, key) == expected, f'{file.name}: invalid {key}')
        icon = package.extractfile('ICON.PNG').read(24)
        require(struct.unpack('>II', icon[16:24]) == (64, 64), 'invalid icon size')
        with tarfile.open(fileobj=io.BytesIO(app), mode='r:gz') as inner:
            compose = inner.extractfile('docker/docker-compose.yaml').read().decode()
            expected = 'image: ${DOCKER_MIRROR}' + IMAGE + ':v' + value
            require([line.strip() for line in compose.splitlines() if line.strip().startswith('image:')] == [expected],
                    f'{file.name}: wrong image')
        # 只复制普通回调脚本，直接验证安装包里的内容。
        with tempfile.TemporaryDirectory() as tmp:
            cmd = Path(tmp) / 'cmd'
            cmd.mkdir()
            for item in package:
                if item.isfile() and Path(item.name).parent == Path('cmd'):
                    require(item.mode & 0o111, f'{item.name}: not executable')
                    target = cmd / Path(item.name).name
                    target.write_bytes(package.extractfile(item).read())
                    target.chmod(0o755)
            subprocess.run([sys.executable, '-IB', '-m', 'unittest', 'discover', '-s', 'tests/packaging',
                            '-p', 'test_fnos_network.py'], cwd=ROOT, env=dict(os.environ, FNOS_PACKAGE=tmp), check=True)


def prepare(output):
    value = version()
    dist = ROOT / 'internal/webui/dist-fnos'
    scripts = list((dist / 'assets').glob('*.js'))
    require(any(p.name.startswith('BrowserApp-') for p in scripts), 'missing browser bundle')
    code = b''.join(p.read_bytes() for p in scripts)
    require(('v' + value).encode() in code, 'wrong embedded UI version')
    for marker in (b'TrayApp-', b'SettingsApp-', b'useDesktopUtilities-', b'gateway-takeover-flow', b'dhcp-config-group'):
        require(marker not in code and not any(marker.decode() in p.name for p in scripts), f'unexpected {marker!r}')
    files = [PKG / f'opensurge_{value}_{arch}.fpk' for arch in ('x86', 'arm')]
    for file, arch in zip(files, ('x86', 'arm')):
        check_package(file, arch, value)
    output.mkdir()
    shutil.copytree(dist, output / 'dist-fnos')
    with (output / 'SHA256SUMS').open('w') as sums:
        for file in files:
            shutil.copyfile(file, output / file.name)
            sums.write(f'{hashlib.sha256(file.read_bytes()).hexdigest()}  {file.name}\n')
    print(f'Validated fnOS v{value}')


def check_order(releases):
    # GitHub 按发布时间返回，不能直接拿第一条当作最高版本。
    current = tuple(map(int, version().split('.')))
    for tag in releases.splitlines():
        if re.fullmatch(r'v[0-9]+\.[0-9]+\.[0-9]+', tag):
            require(current > tuple(map(int, tag[1:].split('.'))), f'release must be newer than {tag}')


if __name__ == '__main__':
    if sys.argv[1] == '--order':
        check_order(Path(sys.argv[2]).read_text())
    else:
        prepare(Path(sys.argv[1]))
