"""One autonomous measured phase; executes on frontend, standard library only."""
import http.client
import json
import math
from pathlib import Path
import signal
import subprocess
import sys
import time
import traceback

import test_experiment1_prometheus as prom


def atomic_json(path, value):
    path = Path(path)
    temp = path.with_suffix(path.suffix + '.tmp')
    temp.write_text(json.dumps(value, indent=2, allow_nan=False))
    temp.replace(path)


def meter_snapshot(chain):
    text = subprocess.check_output(
        ['sudo', '-n', 'iptables', '-w', '-t', 'mangle', '-L', chain, '-nvx'], text=True)
    rows = [line.split() for line in text.splitlines() if 'RETURN' in line.split()]
    if len(rows) != 1:
        raise RuntimeError('Unexpected packet counter output: ' + text)
    return {'packets': int(rows[0][0]), 'ip_bytes': int(rows[0][1])}


def post_completion(c, index):
    prompt = c['prompts'][index % len(c['prompts'])]
    payload = {'prompt': prompt, 'n_predict': c['output_tokens'], 'temperature': 0,
               'seed': 42, 'cache_prompt': False, 'ignore_eos': True, 'stream': False}
    connection = http.client.HTTPConnection(c['frontend_ip'], c.get('inference_port', 6060), timeout=60)
    start = time.perf_counter()
    try:
        connection.request('POST', '/completion', body=json.dumps(payload),
                           headers={'Content-Type': 'application/json'})
        response = connection.getresponse()
        body = response.read()
        elapsed = time.perf_counter() - start
        if response.status != 200:
            raise RuntimeError(f'Inference HTTP {response.status}: {body[:500]!r}')
        data = json.loads(body)
        if data.get('tokens_predicted') != c['output_tokens']:
            raise RuntimeError(f"Expected {c['output_tokens']} tokens; got {data.get('tokens_predicted')}")
        # Native endpoint documents these timings; retain full responses too.
        return {'request_index': index, 'prompt_index': index % len(c['prompts']),
                'elapsed_seconds': elapsed, 'output_tokens': data['tokens_predicted'],
                'decode_tokens_per_second': data.get('timings', {}).get('predicted_per_second'),
                'request': payload, 'response': data}
    finally:
        connection.close()


def audit_prometheus(c, started, ended):
    """Read raw stored samples AFTER measurement; no Python scraping threads."""
    interval = c['scrape_interval_seconds']
    selector = ('{job="fabric_nodes",__name__=~"up|scrape_samples_scraped|'
                'scrape_samples_post_metric_relabeling|scrape_duration_seconds"}')
    window = math.ceil(ended - started) + 3
    data = prom.api('/api/v1/query', {
        'query': selector + f'[{window}s]', 'time': f'{ended:.6f}'})
    if data['resultType'] != 'matrix':
        raise RuntimeError('Expected raw Prometheus range-vector samples')
    exporter_port = c.get('exporter_port', 9100)
    expected = {f'{ip}:{exporter_port}' for ip in c['workers'].values()}
    by_metric = {}
    raw = data['result']
    for row in raw:
        metric = row['metric']['__name__']
        instance = row['metric']['instance']
        values = [(float(t), float(v)) for t, v in row['values'] if started <= float(t) <= ended]
        by_metric.setdefault(metric, {})[instance] = values
    reasons, gaps = [], []
    failures = 0
    counts = {}
    for metric in ('up', 'scrape_samples_scraped', 'scrape_samples_post_metric_relabeling',
                   'scrape_duration_seconds'):
        series = by_metric.get(metric, {})
        if set(series) != expected:
            reasons.append(f'{metric}: missing or unexpected worker series')
        for instance in expected:
            values = series.get(instance, [])
            if not values:
                reasons.append(f'{metric}: no measured samples for {instance}')
                continue
            if any(not math.isfinite(value) for _, value in values):
                reasons.append(f'{metric}: non-finite value for {instance}')
            if metric == 'up':
                counts[instance] = len(values)
                failed = sum(value != 1 for _, value in values)
                failures += failed
                if failed:
                    reasons.append(f'{instance}: failed Prometheus scrapes')
                timestamps = [started, *[t for t, _ in values], ended]
                for a, b in zip(timestamps, timestamps[1:]):
                    if b - a > 1.5 * interval:
                        gaps.append({'instance': instance, 'from': a, 'to': b, 'seconds': b-a})
            elif metric in ('scrape_samples_scraped', 'scrape_samples_post_metric_relabeling'):
                if any(value <= 0 for _, value in values):
                    reasons.append(f'{instance}: empty scrapes during measurement')
    if gaps:
        reasons.append('Prometheus scrape cadence gaps during measurement')
    return {'raw_series': raw, 'scrape_failures': failures, 'cadence_gaps': gaps,
            'measured_scrape_counts': {name: counts.get(f'{ip}:{exporter_port}', 0)
                                       for name, ip in c['workers'].items()},
            'invalid_reasons': list(dict.fromkeys(reasons))}


def stats_request(host, port):
    start_ns = time.time_ns()
    connection = http.client.HTTPConnection(host, port, timeout=5)
    try:
        connection.request('GET', '/experiment/stats')
        response = connection.getresponse()
        body = response.read()
        if response.status != 200:
            raise RuntimeError(f'Stats HTTP {response.status} at {host}:{port}')
        return {'frontend_start_ns': start_ns, 'frontend_end_ns': time.time_ns(),
                'counters': json.loads(body)}
    finally:
        connection.close()


def agent_stats(c):
    return {name: stats_request(ip, c.get('agent_stats_port', 7778))
            for name, ip in c['workers'].items()}


def bundle_coverage(events, workers, started_ns, ended_ns, interval):
    period_ns = round(interval * 1e9)
    slots = (ended_ns - started_ns) // period_ns
    limit = started_ns + slots * period_ns
    output = {}
    for name, ip in workers.items():
        received = [e for e in events if e['host'] == ip
                    and started_ns <= e['received_unix_ns'] < limit]
        applied = [e for e in events if e['host'] == ip
                   and started_ns <= e['applied_unix_ns'] < limit]
        occupied = {(e['received_unix_ns'] - started_ns) // period_ns for e in received}
        applied_slots = {(e['applied_unix_ns'] - started_ns) // period_ns for e in applied}
        timestamps = [started_ns, *sorted(e['received_unix_ns'] for e in received), limit]
        output[name] = dict(full_slots=slots, received_messages=len(received),
            unique_update_rounds=len({e['round'] for e in received}),
            received_metric_updates=sum(e['metric_updates'] for e in received),
            slots_with_received_bundle=len(occupied), slots_with_applied_bundle=len(applied_slots),
            silent_slot_fraction=(slots-len(occupied))/slots if slots else None,
            max_interarrival_gap_seconds=max((b-a for a,b in zip(timestamps,timestamps[1:])), default=0)/1e9,
            max_apply_seconds=max((e['applied_unix_ns']-e['received_unix_ns'] for e in received), default=0)/1e9)
    return {'interval_seconds': interval, 'window_start_ns': started_ns, 'window_end_ns': limit,
            'ignored_trailing_ns': ended_ns-limit, 'per_worker': output}


def agent_deltas(before, after):
    result = {}
    fields = ('collection_attempts', 'collection_success', 'collection_failures',
              'collection_total_ns', 'model_rounds', 'model_total_ns',
              'model_overruns', 'send_success', 'send_failures')
    for name in before:
        a, b = before[name], after[name]
        counters = {field: b['counters'][field]-a['counters'][field] for field in fields}
        elapsed = ((b['frontend_start_ns']+b['frontend_end_ns'])
                   -(a['frontend_start_ns']+a['frontend_end_ns'])) / 2e9
        counters.update(observation_bracket_seconds=elapsed,
                        actual_collection_hz=counters['collection_success']/elapsed if elapsed > 0 else None,
                        collection_max_ns_since_agent_start=b['counters']['collection_max_ns'],
                        model_max_ns_since_agent_start=b['counters']['model_max_ns'])
        result[name] = counters
    return result


def run(c):
    directory = Path(c['directory'])
    directory.mkdir(parents=True, exist_ok=True)
    status_path = directory / 'status.json'
    is_proxy = c['mode'].startswith('promemon')
    report = {'config': c, 'status': 'running', 'requests': [],
              'monitoring_client': 'none' if c['mode'] == 'none' else 'prometheus',
              'scrape_failures': 0, 'scrape_cadence_gaps': 0,
              'measured_scrape_counts': {name: 0 for name in c['workers']}}
    def status(stage, **extra):
        atomic_json(status_path, {'state': 'running', 'stage': stage, **extra})
    try:
        if c['mode'] != 'none':
            status('waiting for Prometheus targets')
            deadline = time.monotonic() + 45
            expected = {f"{ip}:{c.get('exporter_port', 9100)}" for ip in c['workers'].values()}
            while True:
                try:
                    snapshot = prom.healthy_snapshot(c)
                    report['prometheus_startup'] = snapshot
                    error = str(snapshot['reasons'])
                    # Even overloaded targets must be measured, not silently discarded.
                    if {t['labels'].get('instance') for t in snapshot['targets']} == expected:
                        break
                except (OSError, RuntimeError) as problem:
                    error = str(problem)
                if time.monotonic() > deadline:
                    raise RuntimeError('Prometheus target discovery did not complete: ' + error)
                time.sleep(1)
        status('warmup')
        started = time.monotonic()
        report['warmup_requests'] = [post_completion(c, i) for i in range(len(c['prompts']))]
        time.sleep(max(0, c['warmup_seconds'] - (time.monotonic() - started)))
        if c['mode'] != 'none':
            report['prometheus_before'] = prom.healthy_snapshot(c)
        if is_proxy:
            report['agent_before'] = agent_stats(c)
            # Check instrumentation exists, without fetching/storing exact metric values.
            report['coordinator_before'] = stats_request(c.get('stats_host', '127.0.0.1'), c.get('stats_port', 8081))

        before = meter_snapshot(c['chain'])
        t0 = time.perf_counter()
        report['measurement_start'] = t0
        report['measurement_start_unix_ns'] = time.time_ns()
        report['measurement_start_unix'] = report['measurement_start_unix_ns']/1e9
        index = 0
        while index < c['requests_per_phase'] or time.perf_counter()-t0 < c.get('minimum_measure_seconds', 0):
            status('measuring', completed_requests=index)
            report['requests'].append(post_completion(c, index))
            atomic_json(directory / 'partial.json', report)
            index += 1
        t1 = time.perf_counter()
        report['measurement_end_unix_ns'] = time.time_ns()
        report['measurement_end_unix'] = report['measurement_end_unix_ns']/1e9
        after = meter_snapshot(c['chain'])
        report['measurement_end'] = t1
        report['measurement_seconds'] = t1-t0
        report['monitoring_network'] = {key: after[key]-before[key] for key in before}
        report['monitoring_network']['ip_bytes_per_second'] = report['monitoring_network']['ip_bytes']/(t1-t0)
        reasons = []
        if is_proxy:
            report['agent_after'] = agent_stats(c)
            report['agent_counter_deltas'] = agent_deltas(report['agent_before'], report['agent_after'])
            stats = stats_request(c.get('stats_host', '127.0.0.1'), c.get('stats_port', 8081))
            report['coordinator_after'] = stats
            report['bundle_coverage'] = bundle_coverage(stats['counters'].get('events') or [], c['workers'],
                report['measurement_start_unix_ns'], report['measurement_end_unix_ns'], c['scrape_interval_seconds'])
            if stats['counters'].get('event_overflow'):
                reasons.append('receiver event buffer overflow')
            if any(d['collection_failures'] or d['send_failures'] for d in report['agent_counter_deltas'].values()):
                reasons.append('agent collection or send failures')
            if any(d['model_overruns'] for d in report['agent_counter_deltas'].values()):
                reasons.append('agent model processing exceeded the requested period')
            if any(d['actual_collection_hz'] is None or
                   d['collection_success'] < d['observation_bracket_seconds']/c['scrape_interval_seconds']-1.5
                   for d in report['agent_counter_deltas'].values()):
                reasons.append('agent collection cadence fell below the requested rate')
        if c['mode'] != 'none':
            status('checking Prometheus ingestion')
            time.sleep(c['scrape_interval_seconds'])
            audit = audit_prometheus(c, report['measurement_start_unix'], report['measurement_end_unix'])
            report['prometheus_audit'] = audit
            report['scrape_failures'] = audit['scrape_failures']
            report['scrape_cadence_gaps'] = len(audit['cadence_gaps'])
            report['measured_scrape_counts'] = audit['measured_scrape_counts']
            reasons.extend(audit['invalid_reasons'])
            report['prometheus_after'] = prom.healthy_snapshot(c)
            if not report['prometheus_after']['ready']:
                reasons.append('Prometheus host metrics not healthy after measurement')
        elif report['monitoring_network']['ip_bytes']:
            reasons.append('monitoring traffic detected in the no-monitoring baseline')
        report['invalid_reasons'] = list(dict.fromkeys(reasons))
        report['status'] = 'complete'
        report['valid'] = not reasons
    except BaseException as error:
        report['status'] = 'failed'
        report['valid'] = False
        report['error'] = repr(error)
        report['traceback'] = traceback.format_exc()
    finally:
        atomic_json(directory / 'result.json', report)
        atomic_json(status_path, {'state': report['status'], 'valid': report['valid'],
                                  'error': report.get('error'),
                                  'invalid_reasons': report.get('invalid_reasons', [])})
    return report


if __name__ == '__main__':
    def interrupted(signum, frame):
        raise SystemExit(f'Signal {signum}')
    signal.signal(signal.SIGTERM, interrupted)
    signal.signal(signal.SIGINT, interrupted)
    result = run(json.loads(Path(sys.argv[1]).read_text()))
    raise SystemExit(0 if result['valid'] else 1)
