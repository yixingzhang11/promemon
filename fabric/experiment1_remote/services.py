"""Remote service control for experiment 1 (stdlib only)."""
import hashlib
import http.client
import json
import os
import re
from pathlib import Path
import signal
import subprocess
import sys
import time

HOME = Path('/home/ubuntu')
BASE = HOME / 'promemon-monitoring'
LLAMA = HOME / 'promemon-llama/build/bin'
_CHILDREN = {}


def alive(pid):
    try:
        return Path(f'/proc/{pid}/stat').read_text().split(') ')[1][0] != 'Z'
    except (FileNotFoundError, ProcessLookupError):
        return False


def stop(pidfile, expected):
    p = Path(pidfile)
    if not p.exists():
        return
    pid = int(p.read_text().strip())
    if alive(pid):
        try:
            argv = Path(f'/proc/{pid}/cmdline').read_bytes().split(b'\0')
        except (FileNotFoundError, ProcessLookupError):
            p.unlink(missing_ok=True)
            return
        if not any(expected.encode() in arg for arg in argv):
            raise RuntimeError(f'Refusing to stop unexpected process {pid}: {argv!r}')
        for sig, seconds in [(signal.SIGINT, 3), (signal.SIGTERM, 2), (signal.SIGKILL, 1)]:
            if not alive(pid):
                break
            try:
                os.kill(pid, sig)
            except ProcessLookupError:
                break
            deadline = time.monotonic() + seconds
            while alive(pid) and time.monotonic() < deadline:
                time.sleep(.1)
        if alive(pid):
            raise RuntimeError(f'Could not stop PID {pid}')
    p.unlink(missing_ok=True)
    child = _CHILDREN.pop(pid, None)
    if child is not None:
        child.wait(timeout=1)


def launch(argv, pidfile, logfile, cwd=BASE, extra_env=None):
    env = dict(os.environ)
    env.pop('GGML_RPC_DEBUG', None)
    env.update(extra_env or {})
    Path(logfile).parent.mkdir(parents=True, exist_ok=True)
    with open(logfile, 'ab') as log:
        process = subprocess.Popen([str(x) for x in argv], cwd=cwd, env=env,
                                   stdout=log, stderr=log, stdin=subprocess.DEVNULL,
                                   start_new_session=True)
    Path(pidfile).write_text(str(process.pid))
    time.sleep(.4)
    if process.poll() is not None:
        raise RuntimeError(f'Service exited. Log: {Path(logfile).read_text()[-4000:]}')
    _CHILDREN[process.pid] = process
    return process.pid


def iptables(*args):
    return subprocess.check_output(['sudo', '-n', 'iptables', '-w', '-t', 'mangle',
                                    *args], text=True)


def meter_rules(chain, ips):
    for ip in ips:
        yield ['INPUT', '-s', ip, '-p', 'tcp', '-m', 'multiport',
               '--ports', '7777,9100', '-j', chain]
        yield ['OUTPUT', '-d', ip, '-p', 'tcp', '-m', 'multiport',
               '--ports', '7777,9100', '-j', chain]


def meter_remove(chain, ips):
    for rule in meter_rules(chain, ips):
        while True:
            try:
                iptables('-C', *rule)
            except subprocess.CalledProcessError:
                break
            iptables('-D', *rule)
    try:
        iptables('-L', chain, '-n')
    except subprocess.CalledProcessError:
        return
    iptables('-F', chain)
    iptables('-X', chain)


def sha256(path):
    digest = hashlib.sha256()
    with open(path, 'rb') as f:
        for chunk in iter(lambda: f.read(1024 * 1024), b''):
            digest.update(chunk)
    return digest.hexdigest()


def inventory(text):
    names = [re.match(r'^([a-zA-Z_:][a-zA-Z0-9_:]*)', line).group(1)
             for line in text.splitlines() if line and not line.startswith('#')]
    high = sum(name.startswith(('node_cpu_', 'node_memory_')) for name in names)
    return {'time_series': len(names),
            'metric_families': sum(line.startswith('# TYPE ') for line in text.splitlines()),
            'cpu_memory_priority1_series': high, 'other_priority5_series': len(names) - high,
            'metric_names': sorted(set(names))}


def exporter_inventory(ip):
    connection = http.client.HTTPConnection(ip, 9100, timeout=5)
    try:
        connection.request('GET', '/metrics', headers={'Accept': 'text/plain; version=0.0.4'})
        response = connection.getresponse()
        text = response.read().decode()
        if response.status != 200:
            raise RuntimeError(f'Exporter {ip}: HTTP {response.status}')
        result = inventory(text)
        if not result['cpu_memory_priority1_series'] or not result['other_priority5_series']:
            raise RuntimeError(f'Exporter {ip}: missing one of the intended priority classes')
        return result
    finally:
        connection.close()


def main(c):
    action, name = c['action'], c['name']
    runtime = c.get('runtime', {})
    frontend = c['frontend_ip']
    workers = c['workers']
    if action == 'preflight':
        required = [LLAMA / ('llama-server' if name == 'frontend' else 'ggml-rpc-server')]
        if name == 'frontend':
            required += [Path(runtime.get('server', BASE / 'bin/promemon-server')), HOME / 'promemon-models/qwen.gguf']
            import test_experiment1_prometheus as prom
            required += [prom.INSTALL / 'prometheus', prom.INSTALL / 'promtool']
            subprocess.check_call(['sudo', '-n', 'iptables', '--version'])
        else:
            required += [Path(runtime.get('node', BASE / 'promemon-node'))]
        for p in required:
            if not p.is_file():
                raise FileNotFoundError(p)
        result = {'name': name, 'uname': list(os.uname()),
                  'sha256': {str(p): sha256(p) for p in required}}
        result['llama_commit'] = subprocess.check_output(
            ['git', '-C', str(HOME / 'promemon-llama'), 'rev-parse', 'HEAD'], text=True).strip()
        if name == 'frontend':
            import shutil
            result['free_disk_bytes'] = shutil.disk_usage(BASE).free
            required = 1024**3
            result['required_free_disk_bytes'] = required
            if result['free_disk_bytes'] < required:
                raise RuntimeError(f"Need {required / 1024**3:.2f} GiB free for the temporary per-phase TSDB; "
                                   f"have {result['free_disk_bytes'] / 1024**3:.2f} GiB. Existing results are preserved.")
            result['prometheus_version'] = subprocess.check_output(
                [str(prom.INSTALL / 'prometheus'), '--version'], text=True, stderr=subprocess.STDOUT).strip()
            result['worker_inventory'] = {
                worker: exporter_inventory(ip)
                for worker, ip in workers.items()}
        return result
    if action == 'stop_phase':
        stop(BASE / 'test_experiment1-phase.pid', 'phase.py')
    elif action == 'stop_promemon':
        stop(BASE / 'promemon.pid', 'promemon-server' if name == 'frontend' else 'promemon-node')
    elif action == 'stop_prometheus':
        stop(BASE / 'prometheus.pid', 'prometheus')
    elif action == 'stop_inference':
        stop(HOME / 'promemon-inference.pid', str(LLAMA / 'llama-server'))
    elif action == 'stop_rpc':
        stop(HOME / 'promemon-rpc.pid', str(LLAMA / 'ggml-rpc-server'))
    elif action in ('start_rpc', 'start_inference'):
        logdir = BASE / 'test_experiment1' / c['run_id']
        if action == 'start_rpc':
            argv = [LLAMA / 'ggml-rpc-server', '--host', c['ip'], '--port', '6666', '--threads', '2']
            pidfile, logfile = HOME / 'promemon-rpc.pid', logdir / 'rpc.log'
        else:
            argv = [LLAMA / 'llama-server', '-m', HOME / 'promemon-models/qwen.gguf',
                    '--alias', 'promemon-test', '--rpc', ','.join(ip + ':6666' for ip in workers.values()),
                    '--device', 'RPC0,RPC1', '--split-mode', 'layer', '--tensor-split', '1,1',
                    '--n-gpu-layers', '99', '--ctx-size', '1024', '--parallel', '1',
                    '--threads', '2', '--threads-batch', '2', '--host', frontend,
                    '--port', '6060', '--metrics']
            pidfile, logfile = HOME / 'promemon-inference.pid', logdir / 'inference.log'
        pid = launch(argv, pidfile, logfile, extra_env={'LD_LIBRARY_PATH': str(LLAMA)})
        return {'pid': pid, 'rpc_debug_logging': False, 'log': str(logfile)}
    elif action == 'start_promemon':
        work = BASE / 'test_experiment1' / c['run_id'] / c['phase_id']
        (work / 'output').mkdir(parents=True, exist_ok=True)
        if name == 'frontend':
            config = {'model': 'sa', 'model_buffer_size': 1, 'dynamic_epsilon': True,
                      'dynamic_epsilon_buffer': c['epsilon_window'],
                      'epsilon_percentage': c['epsilon_fraction'], 'delta': 250,
                      'protocol': 'tcp', 'scrape_interval': 1,
                      'experiment_scrape_interval_ms': c.get('interval_ms', 1000)}
            path = work / 'pipconfig.json'
            path.write_text(json.dumps(config))
            argv = [Path(runtime.get('server', BASE / 'bin/promemon-server'))]
            env = {'PIP_CONFIG_PATH': str(path), 'SERVER_TCPUDP_ADDR': frontend + ':7777',
                   'SERVER_HTTP_ADDR': '127.0.0.1:8081'}
        else:
            path = work / 'priority.json'
            path.write_text(json.dumps(c.get('priority_rules', [{'Pattern': '.*', 'Multiplier': 1}])))
            argv = [Path(runtime.get('node', BASE / 'promemon-node')), '-node', c['ip'] + ':7777',
                    '-proxyserver', frontend + ':7777', '-target', c['ip'] + ':9100',
                    '-interval-ms', str(c.get('interval_ms', 1000)),
                    '-delta', str(c.get('delta_ms', 250)), '-model', 'sa', '-buffer', '1',
                    '-dynamic=true', '-epsilon-percentage', str(c['epsilon_fraction']),
                    '-dyn-eps-buffer', str(c['epsilon_window']), '-priority-config', str(path)]
            env = {'PROMEMON_EXPERIMENT_STATS_ADDR': c['ip'] + ':7778'}
        return {'pid': launch(argv, BASE / 'promemon.pid', work / 'promemon.log', work, env)}
    elif action == 'start_prometheus':
        import socket
        import test_experiment1_prometheus as prom
        work = BASE / 'test_experiment1' / c['run_id'] / c['phase_id']
        work.mkdir(parents=True, exist_ok=True)
        if (work / 'tsdb').exists():
            raise RuntimeError('This phase already has a TSDB. Rerun the first configuration cell for a fresh RUN_ID.')
        with socket.socket() as test:
            test.bind(('127.0.0.1', prom.API_PORT))
        path = work / 'prometheus.yml'
        path.write_text(prom.config_text(c['mode'], workers, interval=c.get('scrape_interval_seconds', 1)))
        checked = subprocess.run([str(prom.INSTALL / 'promtool'), 'check', 'config', str(path)],
                                 capture_output=True, text=True, timeout=20)
        if checked.returncode:
            raise RuntimeError(checked.stdout + checked.stderr)
        args = [prom.INSTALL / 'prometheus', '--config.file=' + str(path),
                '--web.listen-address=127.0.0.1:' + str(prom.API_PORT),
                '--storage.tsdb.path=' + str(work / 'tsdb'),
                '--storage.tsdb.retention.time=1d', '--storage.tsdb.retention.size=256MB',
                '--log.level=info']
        pid = launch(args, BASE / 'prometheus.pid', work / 'prometheus.log', work)
        (work / 'temporary-tsdb-owner.json').write_text(json.dumps({
            'run_id': c['run_id'], 'phase_id': c['phase_id'], 'pid': pid}))
        return {'pid': pid,
                'config': str(path), 'version': prom.VERSION}
    elif action == 'cleanup_tsdb':
        import shutil
        for component in (c['run_id'], c['phase_id']):
            if not re.fullmatch(r'[A-Za-z0-9_-]+', component):
                raise RuntimeError('Unsafe temporary TSDB identifier')
        work = BASE / 'test_experiment1' / c['run_id'] / c['phase_id']
        marker = work / 'temporary-tsdb-owner.json'
        if marker.exists():
            owner = json.loads(marker.read_text())
            if owner['run_id'] != c['run_id'] or owner['phase_id'] != c['phase_id'] or alive(owner['pid']):
                raise RuntimeError('Temporary TSDB ownership/process check failed')
            path = work / 'tsdb'
            if path.is_symlink():
                raise RuntimeError('Refusing to remove a symlinked TSDB')
            if path.exists():
                shutil.rmtree(path)
            marker.unlink()
    elif action == 'cleanup_run_tsdb':
        root = BASE / 'test_experiment1' / c['run_id']
        if not re.fullmatch(r'[A-Za-z0-9_-]+', c['run_id']):
            raise RuntimeError('Unsafe temporary TSDB run identifier')
        for marker in root.glob('*/temporary-tsdb-owner.json'):
            main(dict(c, action='cleanup_tsdb', phase_id=marker.parent.name))
    elif action == 'launch_phase':
        config = c['config']
        work = Path(config['directory'])
        work.mkdir(parents=True, exist_ok=True)
        path = work / 'config.json'
        path.write_text(json.dumps(config, indent=2))
        for filename in ('status.json', 'result.json', 'partial.json'):
            (work / filename).unlink(missing_ok=True)
        pid = launch(['python3', '-u', BASE / 'test_experiment1-phase.py', path],
                     BASE / 'test_experiment1-phase.pid', work / 'phase.log')
        return {'pid': pid}
    elif action == 'phase_status':
        path = Path(c['directory']) / 'status.json'
        state = json.loads(path.read_text()) if path.exists() else {'state': 'starting'}
        state['alive'] = alive(c['pid'])
        return state
    elif action == 'wait_rpc':
        import socket
        for ip in workers.values():
            for attempt in range(20):
                try:
                    with socket.create_connection((ip, 6666), timeout=2):
                        pass
                    break
                except OSError:
                    if attempt == 19:
                        raise
                    time.sleep(1)
    elif action == 'wait_inference':
        for attempt in range(60):
            connection = http.client.HTTPConnection(frontend, 6060, timeout=2)
            try:
                connection.request('GET', '/health')
                response = connection.getresponse()
                response.read()
                if response.status == 200:
                    break
            except OSError:
                pass
            finally:
                connection.close()
            time.sleep(1)
        else:
            raise RuntimeError('Inference not ready; inspect inference.log')
    elif action == 'diagnostics':
        import zipfile
        work = BASE / 'test_experiment1' / c['run_id']
        archive = str(work) + '-diagnostics.zip' if work.exists() else None
        if archive:
            with zipfile.ZipFile(archive, 'w', compression=zipfile.ZIP_DEFLATED) as out:
                for path in work.rglob('*'):
                    relative = path.relative_to(work)
                    if path.is_file() and 'tsdb' not in relative.parts:
                        out.write(path, relative)
        return {'archive': archive}
    elif action == 'runtime_build':
        status = BASE / 'experiment1-runtime-status.json'
        if (BASE / 'runtime-build.pid').exists() and alive(int((BASE / 'runtime-build.pid').read_text())):
            return {'state': 'running'}
        status.write_text(json.dumps({'state': 'running', 'stage': 'starting'}))
        # A cached build can finish quickly; do not treat exit(0) as a daemon failure.
        with (BASE / 'runtime-build.log').open('ab') as log:
            p = subprocess.Popen(['python3', str(BASE / 'prepare_runtime.py')],
                                 stdout=log, stderr=log, stdin=subprocess.DEVNULL, start_new_session=True)
        (BASE / 'runtime-build.pid').write_text(str(p.pid))
        return {'state': 'running'}
    elif action == 'runtime_status':
        return json.loads((BASE / 'experiment1-runtime-status.json').read_text())
    elif action == 'meter_install':
        # A fresh chain per run; RETURN counts traffic without accepting/dropping it.
        iptables('-N', c['chain'])
        iptables('-A', c['chain'], '-j', 'RETURN')
        for rule in meter_rules(c['chain'], c['worker_ips']):
            iptables('-I', rule[0], '1', *rule[1:])
    elif action == 'meter_remove':
        meter_remove(c['chain'], c['worker_ips'])
    else:
        raise ValueError(action)
    return {'ok': True, 'action': action}


if __name__ == '__main__':
    print('RESULT_JSON=' + json.dumps(main(json.loads(sys.argv[1]))))
