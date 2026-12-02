"""Install the experiment-1 software on Ubuntu 22.04 x86-64 VMs.

Invoked by the notebook through install_software(). No measurement is performed.
Install logs and a software-identity manifest are retained under BASE.
"""
import hashlib
import http.client
import json
import os
from pathlib import Path
import platform
import re
import shutil
import subprocess
import sys
import tarfile
import time
import urllib.request

HOME = Path('/home/ubuntu')
BASE = HOME / 'promemon-monitoring'
PROMEMON_URL = 'https://github.com/yixingzhang11/promemon.git'
LLAMA_URL = 'https://github.com/ggml-org/llama.cpp.git'
GO_VERSION = '1.25.6'
PROMETHEUS_VERSION = '3.16.0'
EXPORTER_VERSION = '1.13.1'
PROMETHEUS_SHA256 = '68727009472a2c02e1ff7f062fd5b3e637285bffc8fc2d340c76fb449d6e0f34'
EXPORTER_SHA256 = '5c00c5234f1ee45900b25539a5a0ab82146a098c15c16a4ec3bc855b597a6477'


def command(*args, **kwargs):
    print('+', ' '.join(map(str, args)), flush=True)
    subprocess.run(list(map(str, args)), check=True, **kwargs)


def sha256(path):
    digest = hashlib.sha256()
    with Path(path).open('rb') as stream:
        for chunk in iter(lambda: stream.read(1024 * 1024), b''):
            digest.update(chunk)
    return digest.hexdigest()


def download(url, destination, expected_sha256=None):
    """Reuse a verified cache; retry incomplete downloads without publishing partial files."""
    destination = Path(destination)
    destination.parent.mkdir(parents=True, exist_ok=True)
    if destination.exists() and (expected_sha256 is None or sha256(destination) == expected_sha256):
        return destination
    partial = destination.with_suffix(destination.suffix + '.part')
    for attempt in range(3):
        try:
            print('Downloading', url, flush=True)
            with urllib.request.urlopen(url, timeout=60) as source, partial.open('wb') as out:
                shutil.copyfileobj(source, out)
            if expected_sha256 and sha256(partial) != expected_sha256:
                raise RuntimeError('Archive checksum mismatch: ' + str(destination))
            partial.replace(destination)
            return destination
        except (OSError, RuntimeError):
            if attempt == 2:
                raise
            time.sleep(2)


def extract_files(archive, members):
    """Extract only named regular files; never use archive-supplied output paths."""
    with tarfile.open(archive, 'r:gz') as tar:
        for name, destination in members.items():
            info = tar.getmember(name)
            if not info.isfile():
                raise RuntimeError('Expected a regular file: ' + name)
            destination = Path(destination)
            destination.parent.mkdir(parents=True, exist_ok=True)
            temporary = destination.with_suffix('.part')
            with tar.extractfile(info) as source, temporary.open('wb') as out:
                shutil.copyfileobj(source, out)
            temporary.chmod(0o755)
            temporary.replace(destination)


def checkout(url, revision, destination):
    """Fetch an explicit public revision; refuse to overwrite a different or dirty checkout."""
    if not re.fullmatch(r'[0-9a-f]{40}', revision):
        raise ValueError('Pin the full 40-character Git commit in the notebook')
    destination = Path(destination)
    if not destination.exists():
        command('git', 'init', destination)
        command('git', '-C', destination, 'remote', 'add', 'origin', url)
    origin = subprocess.check_output(
        ['git', '-C', str(destination), 'remote', 'get-url', 'origin'], text=True).strip()
    if origin.rstrip('/') != url:
        raise RuntimeError('Unexpected checkout origin at ' + str(destination) + ': ' + origin)
    dirty = subprocess.check_output(
        ['git', '-C', str(destination), 'status', '--porcelain', '--untracked-files=no'], text=True)
    if dirty:
        raise RuntimeError('Tracked files were edited at ' + str(destination) + '; preserve them before reinstalling')
    command('git', '-C', destination, 'fetch', '--depth', '1', 'origin', revision)
    command('git', '-C', destination, 'checkout', '--detach', revision)
    actual = subprocess.check_output(
        ['git', '-C', str(destination), 'rev-parse', 'HEAD'], text=True).strip()
    if actual != revision:
        raise RuntimeError('Git revision verification failed')
    return actual


def system_packages():
    command('sudo', '-n', 'apt-get', 'update', '-qq')
    command('sudo', '-n', 'env', 'DEBIAN_FRONTEND=noninteractive', 'apt-get', 'install', '-y', '--no-install-recommends',
            'git', 'cmake', 'build-essential', 'curl', 'ca-certificates',
            'libcurl4-openssl-dev', 'python3', 'iptables')
    command('sudo', '-n', 'apt-get', 'clean')
    return {'system_packages': 'installed'}


def llama(c):
    source = HOME / 'promemon-llama'
    revision = checkout(LLAMA_URL, c['llama_commit'], source)
    command('cmake', '-S', source, '-B', source / 'build', '-DCMAKE_BUILD_TYPE=Release',
            '-DGGML_RPC=ON', '-DLLAMA_BUILD_TESTS=OFF', '-DLLAMA_BUILD_EXAMPLES=OFF',
            '-DLLAMA_BUILD_SERVER=ON')
    target = 'llama-server' if c['name'] == 'frontend' else 'ggml-rpc-server'
    command('cmake', '--build', source / 'build', '--parallel', '2', '--target', target)
    return {'llama_commit': revision, 'binary_sha256': sha256(source / 'build/bin' / target)}


def install_go():
    target = BASE / 'go'
    executable = target / 'bin/go'
    expected = 'go version go' + GO_VERSION + ' linux/amd64'
    if executable.exists():
        version = subprocess.check_output([str(executable), 'version'], text=True).strip()
        if version != expected:
            raise RuntimeError('Different Go SDK already exists at ' + str(target))
        return
    if target.exists():
        raise RuntimeError('Incomplete Go installation at ' + str(target) + '; inspect it before retrying')
    # The official manifest supplies the archive checksum for this exact release.
    with urllib.request.urlopen('https://go.dev/dl/?mode=json&include=all', timeout=60) as response:
        releases = json.load(response)
    release = next(r for r in releases if r['version'] == 'go' + GO_VERSION)
    archive_name = f'go{GO_VERSION}.linux-amd64.tar.gz'
    entry = next(f for f in release['files'] if f['filename'] == archive_name)
    archive = download('https://go.dev/dl/' + archive_name, BASE / archive_name, entry['sha256'])
    # Extract the checksum-verified official SDK into a new staging directory.
    staging = BASE / 'go-install'
    if staging.exists():
        raise RuntimeError('Previous Go extraction is present at ' + str(staging))
    staging.mkdir()
    with tarfile.open(archive, 'r:gz') as tar:
        for member in tar.getmembers():
            parts = Path(member.name).parts
            if not parts or parts[0] != 'go' or '..' in parts or not (member.isfile() or member.isdir()):
                raise RuntimeError('Unexpected SDK archive member: ' + member.name)
        tar.extractall(staging)
    (staging / 'go').replace(target)
    staging.rmdir()
    archive.unlink()
    command(executable, 'version')


def frontend(c):
    install_go()
    release = f'prometheus-{PROMETHEUS_VERSION}.linux-amd64'
    destination = BASE / release
    if not all((destination / name).is_file() for name in ('prometheus', 'promtool')):
        archive = download(
            f'https://github.com/prometheus/prometheus/releases/download/v{PROMETHEUS_VERSION}/{release}.tar.gz',
            BASE / (release + '.tar.gz'), PROMETHEUS_SHA256)
        extract_files(archive, {release + '/' + name: destination / name for name in ('prometheus', 'promtool')})
        archive.unlink()
    version = subprocess.check_output([str(destination / 'prometheus'), '--version'],
                                      text=True, stderr=subprocess.STDOUT)
    if 'version ' + PROMETHEUS_VERSION not in version:
        raise RuntimeError('Unexpected installed Prometheus version')
    # Separate path avoids replacing the original experiment checkout on an existing slice.
    commit = checkout(PROMEMON_URL, c['promemon_commit'], BASE / 'promemon-public-src')
    model = HOME / 'promemon-models/qwen.gguf'
    download(c['model_url'], model, c.get('model_sha256'))
    return {'promemon_origin': PROMEMON_URL, 'promemon_commit': commit,
            'prometheus_version': PROMETHEUS_VERSION, 'go_version': GO_VERSION,
            'model_url': c['model_url'], 'model_sha256': sha256(model)}


def alive(pid):
    try:
        return Path(f'/proc/{pid}/stat').read_text().split(') ')[1][0] != 'Z'
    except (FileNotFoundError, ProcessLookupError):
        return False


def exporter(c):
    release = f'node_exporter-{EXPORTER_VERSION}.linux-amd64'
    binary = BASE / release / 'node_exporter'
    if not binary.is_file():
        archive = download(
            f'https://github.com/prometheus/node_exporter/releases/download/v{EXPORTER_VERSION}/{release}.tar.gz',
            BASE / (release + '.tar.gz'), EXPORTER_SHA256)
        extract_files(archive, {release + '/node_exporter': binary})
        archive.unlink()
    version = subprocess.check_output([str(binary), '--version'],
                                      text=True, stderr=subprocess.STDOUT)
    if 'version ' + EXPORTER_VERSION not in version:
        raise RuntimeError('Unexpected installed node_exporter version')
    pidfile = BASE / 'exporter.pid'
    argv = [str(binary), '--web.listen-address=' + c['ip'] + ':9100', '--web.disable-exporter-metrics']
    if pidfile.exists() and alive(int(pidfile.read_text())):
        pid = int(pidfile.read_text())
        current = Path(f'/proc/{pid}/cmdline').read_bytes().split(b'\0')
        executable = Path(os.fsdecode(current[0]))
        if not executable.is_absolute():
            executable = Path(f'/proc/{pid}/cwd').resolve() / executable
        if executable.resolve() != binary.resolve() or current[1:len(argv)] != [a.encode() for a in argv[1:]]:
            raise RuntimeError('exporter.pid belongs to a different process/configuration; inspect before retrying')
    else:
        with (BASE / 'exporter.log').open('ab') as log:
            process = subprocess.Popen(argv, stdout=log, stderr=log, stdin=subprocess.DEVNULL,
                                       start_new_session=True)
        pid = process.pid
        pidfile.write_text(str(pid))
        time.sleep(1)
        if process.poll() is not None:
            raise RuntimeError('node_exporter exited; inspect ' + str(BASE / 'exporter.log'))
    connection = http.client.HTTPConnection(c['ip'], 9100, timeout=10)
    try:
        connection.request('GET', '/metrics')
        response = connection.getresponse()
        body = response.read().decode()
        if response.status != 200 or 'node_cpu_seconds_total' not in body or 'node_memory_MemTotal_bytes' not in body:
            raise RuntimeError('Exporter CPU/memory health check failed')
    finally:
        connection.close()
    return {'node_exporter_version': EXPORTER_VERSION, 'pid': pid, 'binary_sha256': sha256(binary)}


def main(c):
    if platform.machine() != 'x86_64' or Path.home() != HOME:
        raise RuntimeError('Run this installer as ubuntu on an x86-64 Ubuntu VM')
    BASE.mkdir(parents=True, exist_ok=True)
    os.environ['GIT_TERMINAL_PROMPT'] = '0'
    action = c['action']
    print('Installing', action, 'on', c['name'], flush=True)
    if action == 'system':
        result = system_packages()
    elif action == 'llama':
        result = llama(c)
    elif action == 'frontend':
        result = frontend(c)
    elif action == 'exporter':
        result = exporter(c)
    else:
        raise ValueError(action)
    manifest = BASE / ('install-' + action + '.json')
    manifest.write_text(json.dumps(result, indent=2))
    return result


if __name__ == '__main__':
    print('RESULT_JSON=' + json.dumps(main(json.loads(sys.argv[1]))))
