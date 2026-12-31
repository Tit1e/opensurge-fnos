"""在宿主机运行：先归档并校验，再监护一次 fnOS 应用中心升级。仅支持同网段 Docker 版。"""
import argparse
import fcntl
import hashlib
import http.client
import json
import os
from pathlib import Path
import re
import shutil
import ssl
import stat
import subprocess
import tarfile
import tempfile
import time



def require(ok, message):
    if not ok:
        raise RuntimeError(message)


def run(*args, timeout=120):
    return subprocess.run(args, stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=timeout, check=True).stdout


def digest(stream):
    h=hashlib.sha256()
    for block in iter(lambda:stream.read(1024*1024),b''):
        h.update(block)
    return h.hexdigest()


def sha(path):
    with path.open('rb') as f:
        return digest(f)


def inspect():
    return json.loads(run('docker', 'inspect', 'opensurge', timeout=8))[0]


def local(port, path, token=None):
    conn = http.client.HTTPConnection('127.0.0.1', port, timeout=5)
    try:
        conn.request('GET', path, headers={'Authorization': 'Bearer ' + token} if token else {})
        res = conn.getresponse()
        require(res.status == 200, 'local API unavailable')
        return json.loads(res.read())
    finally:
        conn.close()


def notify(app, message):
    store = app / 'state/store'
    try:
        prefs = json.loads((store / 'bark.json').read_bytes())
        if not (prefs.get('enabled') and prefs.get('network')):
            return
        key = (store / 'bark-device-key').read_text().strip()
        conn = http.client.HTTPSConnection('api.day.app', timeout=7, context=ssl.create_default_context())
        conn.request('POST', '/push', json.dumps({'title':'OpenSurge','body':message,'device_key':key,'group':'OpenSurge'}), {'Content-Type':'application/json'})
        response = conn.getresponse()
        print('Bark accepted:', response.status == 200 and json.loads(response.read(4096)).get('code') == 200)
        conn.close()
    except Exception:
        print('Bark unavailable')


def archive(app, dest, fpk, container):
    vol = app.parents[1]
    image = json.loads(run('docker', 'image', 'inspect', container['Image']))[0]
    version = image['Config']['Labels']['org.opencontainers.image.version']
    require(re.fullmatch(r'\d+\.\d+\.\d+', version), 'invalid version')
    require(fpk.name == 'opensurge_'+version+'_x86.fpk', 'wrong rollback package')
    with tarfile.open(fpk) as pkg:
        manifest = pkg.extractfile('manifest').read().decode()
        require(re.search(r'^version\s*=\s*'+re.escape(version)+r'\s*$', manifest, re.M), 'wrong rollback version')
    dest.mkdir(mode=0o700)
    dest.chmod(0o700)
    (dest/'container.json').write_text(json.dumps([container]))
    (dest/'image.json').write_text(json.dumps([image]))
    shutil.copyfile(fpk,dest/fpk.name)
    require(sha(fpk)==sha(dest/fpk.name),'FPK mismatch')
    selectors = {k:v['now'] for k,v in local(9090,'/proxies')['proxies'].items() if v['type']=='Selector'}
    (dest/'selections.json').write_text(json.dumps(selectors))
    tar = dest/('opensurge-v'+version+'-amd64.tar')
    run('docker','save','-o',tar,container['Config']['Image'])
    with tarfile.open(tar) as saved:
        m = json.load(saved.extractfile('manifest.json'))[0]
        require('sha256:'+digest(saved.extractfile(m['Config']))==image['Id'], 'image mismatch')
        require(['sha256:'+digest(saved.extractfile(x)) for x in m['Layers']]==image['RootFS']['Layers'], 'layer mismatch')
        print('verified image layers',len(m['Layers']))
    roots=['var/apps/opensurge']+[str(vol.relative_to('/'))+'/@app'+k+'/opensurge' for k in ('center','conf','data','home','meta','temp')]
    with tempfile.TemporaryDirectory(dir=dest) as t:
        run('cp','-a','--parents','--reflink=auto',*['/'+x for x in roots],t)
        records={}
        for root in roots:
            for path in [Path(t)/root,*(Path(t)/root).rglob('*')]:
                name=str(path.relative_to(t)); st=path.lstat();info=[st.st_uid,st.st_gid,stat.S_IMODE(st.st_mode)]
                if path.is_symlink():info.append(os.readlink(path))
                elif path.is_file():info.append(sha(path))
                else:require(path.is_dir(),'unexpected file type')
                records[name]=info
        archive_path=dest/'fnos-app.tar.gz'
        run('tar','--acls','--xattrs','--numeric-owner','-I','gzip -1','-cf',archive_path,'-C',t,*roots)
        with tarfile.open(archive_path) as saved:
            require(set(saved.getnames())==set(records),'archive inventory mismatch')
            for e in saved:
                info=records[e.name];require(info[:3]==[e.uid,e.gid,e.mode],'metadata mismatch')
                if e.isfile() or e.islnk():require(digest(saved.extractfile(e))==info[3],'file mismatch')
                if e.issym():require(e.linkname==info[3],'link mismatch')
        print('verified archive entries',len(records))
        (dest/'files.json').write_text(json.dumps(records))
    files=sorted(dest.iterdir());require(len(files)==7,'incomplete backup')
    checks={x.name:sha(x) for x in files}
    (dest/'SHA256SUMS').write_text(''.join(h+'  '+name+'\n' for name,h in checks.items()))
    for f in dest.iterdir():f.chmod(0o600)
    verify(dest,checks)
    return checks


def verify(dest,checks):
    require(all(sha(dest/name)==value for name,value in checks.items()),'backup checksum mismatch')


def health(app):
    port=int((app/'.port').read_text());key=(app/'state/store/control-token').read_text().strip()
    overview=local(port,'/api/v1/overview',key);s=overview['status']
    if s['gateway']!='running' or s['tun']!='ready' or s['forwarding']!='enabled' or overview['mihomo_recovery'].get('local')!='healthy':return False
    ip=s['lan_ip']
    for protocol in ['+tcp','+notcp']:
        answer=run('dig','@'+ip,'+short','+time=2','+tries=1',protocol,'www.gstatic.com','A',timeout=4)
        if not answer.strip():return False
    return True


def proxy_test(app):
    import yaml
    port=int(yaml.safe_load((app/'state/mihomo.yaml').read_bytes())['mixed-port'])
    for url in ['https://www.gstatic.com/generate_204','https://github.com/']:
        try:
            run('curl','--max-time','8','-fsS','--noproxy','','--proxy','http://127.0.0.1:'+str(port),'-o','/dev/null',url,timeout=10)
            return True
        except subprocess.SubprocessError:pass
    return False


def rollback(app,dest,checks,previous,target):
    # 仅恢复已核实的旧镜像，不覆盖 fnOS 注册信息、不解包历史 PID、不覆盖用户新配置。
    verify(dest,checks)
    current=inspect();require(current['Image']==target and current['Id']!=previous['Id'],'target changed')
    require(json.loads((app/'state/store/gateway-desired.json').read_bytes())['running'],'manual stop')
    require(current['Config']['Labels']['com.docker.compose.project']=='opensurge','unexpected compose owner')
    old=previous['Image'];require(run('docker','image','inspect',old,'--format','{{.Id}}').decode().strip()==old,'old image missing')
    files=json.loads((dest/'files.json').read_bytes())
    for name in ['config/config.yaml','config/data/device-policy.json','state/store/global-profile-overlay.yaml']:
        f=app/name;require(sha(f)==files[str(f.relative_to('/'))][3],'configuration changed')
    # 不执行来自应用目录的 Compose 指令。只构造已知的 fnOS 网关权限与挂载。
    service={'image':old,'container_name':'opensurge','network_mode':'host','restart':'unless-stopped',
             'cap_add':['NET_ADMIN','NET_RAW','SYS_ADMIN'],'devices':['/dev/net/tun:/dev/net/tun']}
    compose={'services':{'opensurge':service}}
    service['volumes']=[str(app/'config')+':/etc/opensurge',str(app/'state')+':/var/lib/opensurge']
    service['environment']={e.split('=',1)[0]:e.split('=',1)[1].replace('$','$$') for e in previous['Config']['Env'] if e.startswith(('TZ=','OPENSURGE_'))}
    path=dest/'runtime-rollback.json';path.write_text(json.dumps(compose));path.chmod(0o600)
    run('docker','compose','-p','opensurge','-f',path,'up','-d','--no-build','--pull','never','opensurge')
    require(inspect()['Image']==old,'rollback image mismatch')


def watch(app,dest,checks,previous,target):
    deadline=time.monotonic()+1200
    while time.monotonic()<deadline:
        try:current=inspect()
        except subprocess.SubprocessError:time.sleep(2);continue
        if current['Image']==target and current['Id']!=previous['Id']:break
        time.sleep(2)
    else:raise RuntimeError('no target launch; inspect fnOS installer')
    for phase in ['upgrade','rollback']:
        deadline=time.monotonic()+120;success=0
        while time.monotonic()<deadline:
            try:ok=health(app)
            except Exception:ok=False
            success=success+1 if ok else 0
            if success>=2:
                require(inspect()['Image']==(target if phase=='upgrade' else previous['Image']),'image changed')
                proxy=proxy_test(app);print(phase,'DNS/TUN OK; proxy:',proxy)
                msg='升级后本地网关检查通过。' if phase=='upgrade' else '升级失败，已回退运行镜像，请检查应用中心版本。'
                notify(app,msg+('代理检查通过。' if proxy else '外网检测异常，请检查上游。'));return
            time.sleep(5)
        if phase=='rollback':raise RuntimeError('rollback needs attention')
        print('local checks failed; rolling back runtime')
        rollback(app,dest,checks,previous,target)


def main():
    parser=argparse.ArgumentParser();parser.add_argument('previous_fpk',type=Path);parser.add_argument('target');parser.add_argument('--volume',default='/vol2');parser.add_argument('--copy-to',choices=['/vol1','/vol2']);args=parser.parse_args()
    require(os.geteuid()==0 and re.fullmatch('/vol[0-9]+',args.volume),'root and NAS volume required')
    os.umask(0o077);app=Path(args.volume)/'@appdata/opensurge';base=app.parents[1]/'opensurge-backups';base.mkdir(mode=0o700,exist_ok=True)
    require(base.resolve()==base and base.stat().st_uid==0 and not base.stat().st_mode&0o022,'unsafe backup directory')
    lock=(base/'.upgrade-lock').open('a');fcntl.flock(lock,fcntl.LOCK_EX|fcntl.LOCK_NB)
    prev=inspect();require(prev['HostConfig']['NetworkMode']=='host' and prev['State']['Running'] and prev['Config']['Labels']['com.docker.compose.project']=='opensurge','expected running gateway')
    require(re.fullmatch('sha256:[a-f0-9]{64}',args.target) and args.target!=prev['Image'],'invalid target');run('docker','image','inspect',args.target)
    require(health(app),'preflight unhealthy');ver=prev['Config']['Image'].split(':')[-1];require(re.fullmatch(r'v\d+\.\d+\.\d+',ver),'invalid version')
    dest=base/(ver+time.strftime('-%Y%m%d-%H%M%S'));print('backup',dest)
    try:
        checks=archive(app,dest,args.previous_fpk,prev)
        if args.copy_to:
            volume=Path(args.copy_to);require(volume.is_mount() and volume.stat().st_dev!=app.stat().st_dev,'secondary volume unavailable');other=volume/base.name;other.mkdir(mode=0o700,exist_ok=True);require(other.resolve()==other and other.stat().st_uid==0 and not other.stat().st_mode&0o022,'unsafe secondary');shutil.copytree(dest,other/dest.name);verify(other/dest.name,checks)
        require(inspect()['Id']==prev['Id'],'source container changed');print('READY',sha(dest/'SHA256SUMS'),flush=True);notify(app,'升级前配置、镜像与旧安装包已备份并校验。');watch(app,dest,checks,prev,args.target)
    except Exception as err:
        print('FAILED',type(err).__name__,str(err) if type(err)==RuntimeError else 'inspect local state');notify(app,'升级保护检查未完成，请检查应用中心与网关。');raise SystemExit(1)

if __name__=='__main__':main()
