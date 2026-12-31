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


LOG_DIR = Path('/var/log/opensurge-upgrade')
CENTER_LOG = Path('/var/log/trim_app_center/info.log')

# 不保存任意 CLI 文本。输出可能包含向导值、带凭据的地址或终端控制字符。
CLI_HINTS = {
    'already_installed': r'already installed|application \[opensurge\] is installed|已安装',
    'not_installed': r'not installed|未安装',
    'signature': r'signature|unsigned|签名',
    'confirmation': r'confirm|continue\?|\[y/n\]|确认|是否继续',
    'wizard': r'wizard|--env|environment variable|向导|环境变量',
    'permission': r'permission denied|access denied|not permitted|权限不足',
    'dependency': r'dependency|required application|依赖',
    'cancelled': r'cancel|取消',
    'failed': r'failed|\berror\b|失败|错误',
    'success': r'\bsuccess(?:ful(?:ly)?)?\b|成功',
}


def summarize(raw):
    raw = raw or b''
    text = raw[:65536].decode(errors='replace')
    hints = [key for key, pattern in CLI_HINTS.items() if re.search(pattern, text, re.I)]
    codes = re.findall(r'\berror code[ :=]+(-?[0-9]{1,9})\b', text, re.I)
    return {'bytes': len(raw), 'truncated': len(raw) > 65536, 'error_codes': codes[:8],
            'hints': hints or (['unrecognized'] if raw else [])}


class Diagnostics:
    def __init__(self):
        self.unit = 'opensurge-upgrade-' + uuid.uuid4().hex
        self.path = LOG_DIR / (self.unit + '.jsonl')
        self.started = time.monotonic()
        self.stage = 'preflight'
        self.disabled = False
        try:
            LOG_DIR.mkdir(mode=0o700, exist_ok=True)
            st = LOG_DIR.stat()
            if LOG_DIR.resolve() != LOG_DIR or st.st_uid != os.geteuid() or st.st_mode & 0o077:
                raise PermissionError('unsafe diagnostic directory')
            self.path.touch(mode=0o600, exist_ok=False)
            print('升级诊断日志', self.path, flush=True)
        except (OSError, RuntimeError):
            self.disable()

    def disable(self):
        self.disabled = True
        print('无法保存升级诊断日志，监护流程仍将继续。', file=sys.stderr, flush=True)

    def event(self, event, **fields):
        if self.disabled:
            return
        row = dict(time=time.strftime('%Y-%m-%dT%H:%M:%S%z'), elapsed_ms=int((time.monotonic()-self.started)*1000),
                   stage=self.stage, event=event, **fields)
        try:
            with self.path.open('a', encoding='utf-8') as output:
                output.write(json.dumps(row, ensure_ascii=False) + '\n')
        except OSError:
            self.disable()


class CenterEvents:
    """从本次 CLI 调用前的文件末尾观察，不将历史记录或稍后的手动安装归因于 CLI。"""
    def __init__(self, tag, diag):
        self.tag = tag
        self.diag = diag
        self.observed = False
        self.available = False
        try:
            st = CENTER_LOG.stat()
            self.identity = st.st_dev, st.st_ino
            self.offset = st.st_size
            self.available = True
        except OSError:
            diag.event('center_log_unavailable')

    def poll(self, phase):
        if not self.available:
            return
        try:
            with CENTER_LOG.open('rb') as source:
                st = os.fstat(source.fileno())
                if (st.st_dev, st.st_ino) != self.identity or not 0 <= st.st_size-self.offset <= 1024*1024:
                    self.available = False
                    self.diag.event('center_log_gap')
                    return
                source.seek(self.offset)
                data = source.read(st.st_size-self.offset)
        except OSError:
            self.available = False
            self.diag.event('center_log_unavailable')
            return
        complete = data[:data.rfind(b'\n')+1]
        self.offset += len(complete)
        for line in complete.decode(errors='replace').splitlines():
            fields = line.split()
            if not {'appName=opensurge', 'class=upgrade', 'version='+self.tag[1:]}.issubset(fields):
                continue
            kind = 'other'
            if 'msg="upgrade app"' in line:
                kind = 'started'
            elif 'msg="manual package installation authorized"' in line:
                kind = 'authorized'
            elif 'msg=success' in fields:
                kind = 'success'
            if kind != 'other':
                self.observed = True
            stamp = re.search(r'time="([0-9T:+.-]{19,32})"', line)
            self.diag.event('center_task', phase=phase, kind=kind, source_time=stamp[1] if stamp else None,
                            unsigned='signatureStatus=unsigned' in fields)


def install_package(new, tag, diag):
    center = CenterEvents(tag, diag)
    diag.event('cli_start', stdin_tty=sys.stdin.isatty())
    start = time.monotonic()
    try:
        proc = subprocess.run(['appcenter-cli', 'install-fpk', str(new)], timeout=180, capture_output=True)
        code, out, err, outcome = proc.returncode, proc.stdout, proc.stderr, 'exited'
    except subprocess.TimeoutExpired as exc:
        code, out, err, outcome = None, exc.stdout, exc.stderr, 'timeout'
    except OSError as exc:
        code, out, err, outcome = None, None, None, type(exc).__name__
    duration = int((time.monotonic()-start)*1000)
    stdout, stderr = summarize(out), summarize(err)
    diag.event('cli_end', outcome=outcome, returncode=code, duration_ms=duration, stdout=stdout, stderr=stderr)
    center.poll('cli_return')
    evidence = 'observed' if center.observed else 'not_seen' if center.available else 'unknown'
    diag.event('center_at_return', evidence=evidence)
    print('安装命令', outcome, '退出码', code, '耗时', duration, 'ms', '输出提示', stdout['hints'], stderr['hints'], flush=True)
    print('应用中心任务', evidence, '请先核对应用中心进度。若未开始升级，可在监护窗口内手动安装同版 FPK。', flush=True)
    return center


def upgrade(tag):
    if os.geteuid() or os.uname().machine != 'x86_64':
        raise ValueError('requires the x86 fnOS administrator')
    os.umask(0o077)
    version(tag)
    diag = Diagnostics()
    diag.event('begin', target=tag, guard=diag.unit)
    try:
        perform_upgrade(tag, diag)
    except (Exception, KeyboardInterrupt) as exc:
        diag.event('interrupted', error_type=type(exc).__name__, returncode=getattr(exc, 'returncode', None))
        raise


def perform_upgrade(tag, diag):
    current = read('docker', 'inspect', '-f', '{{.Config.Image}}', 'opensurge')
    old = current.split(':')[-1]
    if current != IMAGE + ':' + old or version(tag) <= version(old) or not installed(old):
        raise ValueError('expected a newer stable version and a matching installed app')
    diag.event('source_verified', current=old)
    target = IMAGE + ':' + tag
    with tempfile.TemporaryDirectory() as tmp:
        diag.stage = 'download_previous'
        previous = package(old, Path(tmp))
        diag.stage = 'download_target'
        new = package(tag, Path(tmp))
        diag.stage = 'image'
        subprocess.run(['docker', 'pull', target], check=True, timeout=600)
        image = json.loads(read('docker', 'image', 'inspect', target))[0]
        labels = image['Config']['Labels']
        if image['Architecture'] != 'amd64' or image['Os'] != 'linux' or labels['org.opencontainers.image.version'] != tag[1:] or labels['org.opencontainers.image.source'].lower() != 'https://github.com/tit1e/opensurge-fnos':
            raise ValueError('unexpected image')
        diag.event('image_verified')
        diag.stage = 'confirmation'
        if input(f'{old} → {tag}，将备份并短暂中断网络。输入目标标签确认升级：').strip() != tag:
            diag.event('cancelled')
            return
        # systemd 独立监护，即使 SSH 在网络切换期间断开也继续检查。
        diag.stage = 'backup'
        diag.event('guard_start')
        unit = diag.unit
        subprocess.run(['systemd-run', '--unit=' + unit, '--property=UMask=0077', '--property=RuntimeMaxSec=1700',
                        '/usr/bin/python3', '-IBu', GUARD, str(previous), image['Id'], '--copy-to', '/vol1'], check=True)
        for _ in range(120):
            logs = read('journalctl', '-u', unit, '-o', 'cat', '--no-pager', '-n', '15')
            if re.search(r'^READY [0-9a-f]{64}$', logs, re.M) and read('systemctl', 'is-active', unit) == 'active':
                break
            if 'FAILED' in logs:
                diag.event('backup_failed')
                raise RuntimeError('backup failed')
            time.sleep(2)
        else:
            diag.event('backup_timeout')
            raise RuntimeError('backup timeout')
        if read('docker', 'image', 'inspect', '-f', '{{.Id}}', target) != image['Id'] or not installed(old):
            raise RuntimeError('target or installed app changed')
        diag.event('backup_verified')
        print('双盘备份就绪，正在调用飞牛安装命令。', flush=True)
        diag.stage = 'install'
        center = install_package(new, tag, diag)
        diag.stage = 'verify'
        previous_state = None
        for _ in range(300):
            logs = read('journalctl', '-u', unit, '-o', 'cat', '--no-pager', '-n', '15')
            center.poll('monitor')
            if 'rollback DNS/TUN OK' in logs or 'FAILED' in logs:
                diag.event('rollback' if 'rollback DNS/TUN OK' in logs else 'guard_failed')
                raise RuntimeError('inspect upgrade guard and App Center')
            # 应用重建期间容器可能暂时不存在。观察失败不能终止已启动的监护。
            try:
                target_running = installed(tag)
                image_matches = read('docker', 'inspect', '-f', '{{.Image}}', 'opensurge') == image['Id']
            except (OSError, subprocess.SubprocessError, UnicodeError):
                target_running = image_matches = None
            healthy = 'upgrade DNS/TUN OK' in logs
            state = target_running, image_matches, healthy
            if state != previous_state:
                diag.event('verification', target_running=target_running, image_matches=image_matches, healthy=healthy)
                previous_state = state
            if healthy and target_running and image_matches:
                diag.event('verified', proxy='proxy: True' in logs, task_observed=center.observed)
                print('应用版本、镜像和 DNS/TUN 已核对。', '代理验证通过' if 'proxy: True' in logs else '请复查外网代理')
                return
            time.sleep(5)
        diag.event('verification_timeout')
        raise RuntimeError('upgrade not confirmed')


if __name__ == '__main__':
    if len(sys.argv) != 2:
        sys.exit('usage: opensurge-online-upgrade vX.Y.Z')
    try:
        upgrade(sys.argv[1])
    except Exception as exc:
        sys.exit('未确认升级成功，请核对应用中心及监护日志。' + type(exc).__name__)
