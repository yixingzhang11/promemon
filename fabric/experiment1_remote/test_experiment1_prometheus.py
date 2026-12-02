"""Prometheus configuration and sample audits for experiment 1 (stdlib only)."""


import http.client
import json
import math
from pathlib import Path
import urllib.parse


BASE = Path('/home/ubuntu/promemon-monitoring')
VERSION = '3.16.0'
INSTALL = BASE / f'prometheus-{VERSION}.linux-amd64'
API_PORT = 19090
EXPORTER_PORT = 9100
PROXY_URL = 'http://127.0.0.1:8081'
JOB = 'fabric_nodes'


def config_text(mode, workers, interval=1.0):
    if mode not in ('direct', 'promemon', 'promemon_priority'):
        raise ValueError(mode)
    targets = [f'{ip}:{EXPORTER_PORT}' for ip in workers.values()]
    proxy = f'    proxy_url: {PROXY_URL}\n' if mode.startswith('promemon') else ''
    # Both modes share every setting except the HTTP proxy.
    interval_ms = round(interval * 1000)
    if interval_ms <= 0 or abs(interval_ms / 1000 - interval) > 1e-8:
        raise ValueError('Interval must be a positive whole number of milliseconds')
    timeout_ms = max(1, round(interval_ms * .8))
    return (f'global:\n  scrape_interval: {interval_ms}ms\n  scrape_timeout: {timeout_ms}ms\n'
            '  evaluation_interval: 1s\n'
            'scrape_configs:\n  - job_name: fabric_nodes\n'
            '    scrape_protocols: [PrometheusText0.0.4]\n'
            '    fallback_scrape_protocol: PrometheusText0.0.4\n'
            '    enable_compression: true\n' + proxy +
            '    static_configs:\n      - targets: ' + json.dumps(targets) + '\n')


def api(path, params=None):
    conn = http.client.HTTPConnection('127.0.0.1', API_PORT, timeout=4)
    try:
        query = '?' + urllib.parse.urlencode(params, doseq=True) if params else ''
        conn.request('GET', path + query)
        response = conn.getresponse()
        body = response.read()
        if response.status != 200:
            raise RuntimeError(f'Prometheus HTTP {response.status}: {body[:500]!r}')
        data = json.loads(body)
        if data.get('status') != 'success':
            raise RuntimeError(str(data))
        return data['data']
    finally:
        conn.close()


def query(expression):
    return api('/api/v1/query', {'query': expression})['result']


def healthy_snapshot(c):
    targets = api('/api/v1/targets', {'state': 'active'})['activeTargets']
    host = f'{{job="{JOB}"}}'
    data = {'targets': targets, 'up': query('up' + host),
            'cpu': query('count by (instance) (node_cpu_seconds_total' + host + ')'),
            'memory': query('node_memory_MemTotal_bytes' + host),
            'stored_samples': query('count_over_time(node_memory_MemTotal_bytes' + host + '[15s])'),
            'scrape_samples': query('scrape_samples_scraped' + host)}
    expected = {f'{ip}:{EXPORTER_PORT}' for ip in c['workers'].values()}
    reasons = []
    if {t['labels'].get('instance') for t in targets} != expected:
        reasons.append('unexpected target set')
    if any(t['health'] != 'up' or t.get('lastError') for t in targets):
        reasons.append('targets not healthy')
    for key in ('up', 'cpu', 'memory', 'stored_samples', 'scrape_samples'):
        rows = data[key]
        if {r['metric'].get('instance') for r in rows} != expected:
            reasons.append(f'{key}: missing worker series')
        for row in rows:
            value = float(row['value'][1])
            if not math.isfinite(value) or value <= 0:
                reasons.append(f'{key}: invalid sample')
            if key == 'up' and value != 1:
                reasons.append('target down')
            if key == 'stored_samples' and value < 3:
                reasons.append('waiting for three stored samples per worker')
    yaml = api('/api/v1/status/config')['yaml']
    if (PROXY_URL in yaml) != c['mode'].startswith('promemon'):
        reasons.append('loaded proxy configuration is incorrect')
    data.update(ready=not reasons, reasons=reasons, loaded_config=yaml)
    return data
