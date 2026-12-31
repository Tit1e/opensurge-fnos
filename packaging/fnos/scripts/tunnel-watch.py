"""由宿主机 systemd 定时执行。仅恢复仍在运行且失去本地就绪信号的订阅隧道。"""
import datetime
import http.client
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile
import time

STATE = Path('/var/lib/opensurge-tunnel/watch.json')
REPORT = Path('/vol2/@appdata/opensurge/state/store/tunnel-watch.json')


def connector():
    item = json.loads(subprocess.check_output(['docker', 'inspect', 'sub-tunnel'], timeout=8))[0]
    config = item['Config']
    labels = config['Labels']
    state = item['State']
    if not (item['Name'] == '/sub-tunnel' and labels.get('com.docker.compose.project') == 'sub-tunnel'
            and labels.get('com.docker.compose.service') == 'connector'
            and re.fullmatch(r'cloudflare/cloudflared@sha256:[a-f0-9]{64}', config['Image'])
            and item['HostConfig']['NetworkMode'] == 'host' and not item['HostConfig']['Privileged']
            and state['Status'] == 'running' and not state['Paused'] and not state['Restarting']):
        return None
    started = datetime.datetime.fromisoformat(state['StartedAt'].replace('Z', '+00:00')).timestamp()
    if time.time() - started < 120:
        return None
    return item['Id'], state['StartedAt']


def ready():
    conn = http.client.HTTPConnection('127.0.0.1', 38327, timeout=4)
    try:
        conn.request('GET', '/ready')
        response = conn.getresponse()
        if response.status == 503:
            return False
        if response.status == 200:
            count = json.loads(response.read(4096)).get('readyConnections')
            if type(count) is int and count >= 0:
                return count > 0
    except (ConnectionRefusedError, TimeoutError):
        return False
    except (ValueError, OSError, http.client.HTTPException, AttributeError):
        pass
    finally:
        conn.close()
    return None


def save(path, data):
    with tempfile.NamedTemporaryFile(mode='w', dir=path.parent, delete=False) as f:
        json.dump(data, f)
    os.replace(f.name, path)


def persist(state):
    save(STATE, state)
    if REPORT.parent.is_dir() and REPORT.parent.resolve() == REPORT.parent:
        save(REPORT, {k: state[k] for k in ('state', 'at', 'last', 'failures')})


def tick(old, now):
    identity = connector()
    attempts = [at for at in old.get('attempts', []) if now - at < 3600]
    result = {'attempts': attempts, 'at': now, 'last': old.get('last', 0), 'failures': 0,
              'identity': list(identity or ()), 'state': 'paused'}
    if identity is None:
        return result
    probe = ready()
    if probe is not False:
        result['state'] = 'ok' if probe else 'unknown'
        return result
    consecutive = old.get('identity') == list(identity) and 30 <= now - old.get('at', 0) <= 105
    result['failures'] = (old.get('failures', 0) if consecutive else 0) + 1
    result['state'] = 'observing'
    if result['failures'] < 3:
        return result
    if len(attempts) >= 2 or (attempts and now - attempts[-1] < 600):
        result['state'] = 'limited'
        return result
    if ready() is not False or connector() != identity:
        result.update(state='unknown', failures=0)
        return result
    # 执行前记录，重启超时或定时器重载也不能绕过限额。
    attempts.append(now)
    result.update(last=now, failures=0, state='restarting')
    persist(result)
    try:
        subprocess.run(['docker', 'restart', '--time', '10', identity[0]], check=True,
                       timeout=30, stdout=subprocess.DEVNULL)
        for _ in range(4):
            time.sleep(5)
            if ready() is True:
                result['state'] = 'recovered'
                return result
    except subprocess.SubprocessError:
        pass
    result['state'] = 'failed'
    return result


if __name__ == '__main__':
    os.umask(0o077)
    previous = json.loads(STATE.read_text()) if STATE.exists() else {}
    status = tick(previous, int(time.time()))
    persist(status)
    print(status['state'], status['failures'])
