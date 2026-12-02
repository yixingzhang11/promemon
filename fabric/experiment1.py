"""Reusable FABRIC orchestration for experiment 1.

The notebook exposes the protocol; this module handles remote execution, lifecycle,
phase scheduling and data export. Importing it performs no network or file writes.
Remote measurement/runtime sources live in experiment1_remote/ as ordinary Python.
"""
from dataclasses import dataclass, field
from datetime import datetime, timezone
from pathlib import Path
import csv
import json
import math
import random
import shlex
import statistics
import tempfile
import time
import uuid


def install_software(nodes, names, action, settings=None, addresses=None):
    """Install one software group on selected VMs, retaining a log for every step.

    This is separate from measurement and can be run before creating Experiment1.
    Edit experiment1_remote/install.py for the underlying commands.
    """
    source = Path(__file__).parent / 'experiment1_remote/install.py'
    base = '/home/ubuntu/promemon-monitoring'
    for name in names:
        print(f'{name}: installing {action} (downloads/builds may take several minutes)', flush=True)
        nodes[name].execute('mkdir -p ' + shlex.quote(base), quiet=True)
        remote = base + '/install.py'
        nodes[name].upload_file(local_file_path=str(source), remote_file_path=remote)
        config = dict(settings or {}, action=action, name=name)
        if addresses is not None:
            config['ip'] = addresses[name]
        logfile = base + '/install-' + action + '.log'
        command = (
            'python3 -u ' + shlex.quote(remote) + ' ' + shlex.quote(json.dumps(config))
            + ' > ' + shlex.quote(logfile) + ' 2>&1; '
            + 'install_status=$?; tail -n 25 ' + shlex.quote(logfile) + '; exit "$install_status"'
        )
        stdout, stderr = nodes[name].execute(command, quiet=True, retry=1, timeout=3600)
        matches = [line[len('RESULT_JSON='):] for line in stdout.splitlines()
                   if line.startswith('RESULT_JSON=')]
        if not matches:
            raise RuntimeError(f'{name}: {action} failed; inspect {logfile}\n{stdout}\n{stderr}')
        result = json.loads(matches[-1])
        print(f'READY: {name} / {action}; log: {logfile}', flush=True)
        if action == 'frontend':
            print('Promemon checkout:', result['promemon_origin'], result['promemon_commit'], flush=True)


@dataclass
class Parameters:
    blocks: int = 3
    modes: tuple = ('none', 'direct', 'promemon', 'promemon_priority')
    intervals: tuple = (1.0, 0.8, 0.6, 0.4, 0.2)
    alpha: float = 0.15
    epsilon_window_seconds: int = 30
    warmup_seconds: int = 35
    minimum_measure_seconds: int = 30
    minimum_requests: int = 6
    output_tokens: int = 64
    order_seed: int = 20261201
    keep_tsdb: bool = False
    prompts: tuple = ('Name three common computer network protocols and briefly explain each.', 'Explain why monitoring systems consume network bandwidth.', 'Give two reasons to monitor CPU and memory usage on a server.')
    priority_profiles: dict = field(
        default_factory=lambda: {
            'all1': [{'Pattern': '.*', 'Multiplier': 1}],
            'cpu_memory': [
                {'Pattern': '^node_cpu_', 'Multiplier': 1},
                {'Pattern': '^node_memory_', 'Multiplier': 1},
                {'Pattern': '.*', 'Multiplier': 5},
            ],
        },
    )

    def __post_init__(self):
        if self.blocks < 1 or self.minimum_requests < 1 or self.output_tokens < 1:
            raise ValueError('Repetitions, minimum requests and output tokens must be positive')
        allowed = {'none', 'direct', 'promemon', 'promemon_priority'}
        if not self.modes or len(set(self.modes)) != len(self.modes) or (not set(self.modes) <= allowed):
            raise ValueError('Choose distinct modes from ' + str(sorted(allowed)))
        if not self.intervals or any((t <= 0 or abs(t * 1000 - round(t * 1000)) > 1e-08 for t in self.intervals)):
            raise ValueError('Scrape intervals must be positive whole milliseconds')
        if not 0 <= self.alpha <= 1:
            raise ValueError('alpha must be between zero and one')
        if self.epsilon_window_seconds <= 0 or self.warmup_seconds < self.epsilon_window_seconds + 3:
            raise ValueError('Warmup must exceed the epsilon window by at least three seconds')
        if self.minimum_measure_seconds <= 0 or not self.prompts:
            raise ValueError('A positive measurement duration and nonempty prompts are required')

class Experiment1:
    """One run on an already provisioned/prepared three-node slice.

    Paths on the Ubuntu VMs follow the installation table in the notebook.
    Only the private addresses, slice and result root are user-configurable here.
    """

    def __init__(self, nodes, slice_name, addresses, parameters=None, results_root='test_experiment1_sweep_results'):
        if set(addresses) != {'frontend', 'worker1', 'worker2'} or set(nodes) != set(addresses):
            raise ValueError('Provide frontend, worker1 and worker2 nodes and addresses')
        if len(set(addresses.values())) != 3:
            raise ValueError('Each VM needs a distinct private address')
        self.nodes = nodes
        self.slice_name = slice_name
        self.addresses = dict(addresses)
        self.workers = {name: ip for name, ip in addresses.items() if name != 'frontend'}
        self.parameters = parameters or Parameters()
        self.base = '/home/ubuntu/promemon-monitoring'
        self.run_id = datetime.now(timezone.utc).strftime('%Y%m%dT%H%M%SZ') + '-' + uuid.uuid4().hex[:6]
        self.local = Path(results_root) / self.run_id
        self.local.mkdir(parents=True, exist_ok=False)
        self.remote = f'{self.base}/test_experiment1/{self.run_id}'
        self.chain = 'PX1_' + uuid.uuid4().hex[:12]
        self.service_path = f'{self.base}/test_experiment1-services.py'
        self.phase_script = f'{self.base}/test_experiment1-phase.py'
        self.runtime_info = {}
        self.metadata = {}
        self.results = []

    def remote_python(self, name, source):
        """Execute a short remote operation and decode its JSON marker."""
        stdout, stderr = self.nodes[name].execute('python3 -c ' + shlex.quote(source), quiet=True)
        matches = [line[len('RESULT_JSON='):] for line in stdout.splitlines() if line.startswith('RESULT_JSON=')]
        if not matches:
            raise RuntimeError(f'{name}: remote command failed\n{stdout}\n{stderr}')
        return json.loads(matches[-1])

    def service(self, name, action, **kwargs):
        """Invoke the remote service controller with the same topology on every VM."""
        config = dict(
            action=action,
            name=name,
            ip=self.addresses[name],
            run_id=self.run_id,
            runtime=self.runtime_info,
            workers=self.workers,
            frontend_ip=self.addresses['frontend'],
            **kwargs,
        )
        command = 'python3 ' + shlex.quote(self.service_path) + ' ' + shlex.quote(json.dumps(config))
        stdout, stderr = self.nodes[name].execute(command, quiet=True)
        matches = [line[len('RESULT_JSON='):] for line in stdout.splitlines() if line.startswith('RESULT_JSON=')]
        if not matches:
            raise RuntimeError(f'{name}: {action} failed\n{stdout}\n{stderr}')
        return json.loads(matches[-1])

    def fetch_json(self, path):
        """Download full files rather than parsing a single line of formatted JSON."""
        import tempfile
        with tempfile.TemporaryDirectory() as folder:
            local = Path(folder) / 'result.json'
            self.nodes['frontend'].download_file(local_file_path=str(local), remote_file_path=path)
            return json.loads(local.read_text())

    def stop_promemon(self):
        """Stop Prometheus before its proxies to avoid failed scrapes during teardown."""
        self.service('frontend', 'stop_prometheus')
        for name in [*self.workers, 'frontend']:
            self.service(name, 'stop_promemon')

    def cleanup(self):
        """Stop benchmark monitoring and remove only this run's packet counters and TSDBs."""
        errors = []
        for name, action, extra in [
            ('frontend', 'stop_phase', {}),
            ('frontend', 'stop_prometheus', {}),
            *[(name, 'stop_promemon', {}) for name in self.workers],
            ('frontend', 'stop_promemon', {}),
            ('frontend', 'meter_remove', {'chain': self.chain, 'worker_ips': list(self.workers.values())}),
        ]:
            try:
                self.service(name, action, **extra)
            except Exception as error:
                errors.append(str(error))
        if not self.parameters.keep_tsdb:
            try:
                self.service('frontend', 'cleanup_run_tsdb')
            except Exception as error:
                errors.append(str(error))
        if errors:
            print('Cleanup needs attention:\n' + '\n'.join(errors), flush=True)
        else:
            print('Cleanup complete: Prometheus/Promemon stopped; traffic counters removed.', flush=True)

    def launch_phase(self, config):
        """Poll a detached remote phase; download the complete, multiline JSON result."""
        job = self.service('frontend', 'launch_phase', config=config)
        deadline = time.monotonic() + self.parameters.warmup_seconds + max(self.parameters.minimum_requests * 65, self.parameters.minimum_measure_seconds * 3) + 180
        polls = 0
        while True:
            state = self.service('frontend', 'phase_status', directory=config['directory'], pid=job['pid'])
            if state['state'] in ('complete', 'failed'):
                return self.fetch_json(config['directory'] + '/result.json')
            if not state['alive']:
                raise RuntimeError('Phase process exited. Inspect ' + config['directory'] + '/phase.log')
            if time.monotonic() > deadline:
                raise TimeoutError('Phase exceeded its time budget; cleanup will stop it')
            if polls % 7 == 0:
                print(
                    '  ',
                    state.get('stage', state['state']),
                    state.get('completed_requests', ''),
                    flush=True,
                )
            polls += 1
            time.sleep(2)

    def collect_diagnostics(self):
        """Download logs/configuration/results while excluding temporary TSDB files."""
        for name in self.nodes:
            try:
                output = self.service(name, 'diagnostics')
                if output['archive']:
                    self.nodes[name].download_file(
                        local_file_path=str(self.local / (name + '-diagnostics.zip')),
                        remote_file_path=output['archive'],
                    )
            except Exception as error:
                print(f'Could not collect {name} diagnostics: {error}', flush=True)

    def upload_scripts(self):
        """Upload readable helper sources to the VMs, without starting services."""
        folder = Path(__file__).parent / 'experiment1_remote'
        for name in self.nodes:
            files = {'services.py': self.service_path}
            if name == 'frontend':
                files.update(
                    {
                        'phase.py': self.phase_script,
                        'test_experiment1_prometheus.py': self.base + '/test_experiment1_prometheus.py',
                        'prepare_runtime.py': self.base + '/prepare_runtime.py',
                        'experimentstats.go': self.base + '/experimentstats.go',
                    },
                )
            self.remote_python(
                name,
                'from pathlib import Path; Path(' + repr(self.base) + ").mkdir(parents=True, exist_ok=True); print('RESULT_JSON={}')",
            )
            for source, destination in files.items():
                self.nodes[name].upload_file(
                    local_file_path=str(folder / source),
                    remote_file_path=destination,
                )
            print(name, 'helper sources uploaded', flush=True)

    def prepare_runtime(self):
        """Build an isolated runtime and copy its agent binary to both workers."""
        print('Preparing isolated millisecond runtime (cached after first build)...', flush=True)
        self.service('frontend', 'runtime_build')
        deadline = time.monotonic() + 900
        poll = 0
        while True:
            built = self.service('frontend', 'runtime_status')
            if built['state'] == 'ready':
                self.runtime_info = {key: value for key, value in built.items() if key != 'state'}
                break
            if built['state'] == 'failed':
                raise RuntimeError(
                    'Runtime build failed: ' + str(built.get('error')) + '; inspect ' + self.base + '/runtime-build.log',
                )
            if time.monotonic() > deadline:
                raise TimeoutError('Remote build still active; inspect runtime-build.log before retrying')
            if poll % 5 == 0:
                print('  ', built.get('stage', 'starting'), flush=True)
            poll += 1
            time.sleep(2)
        with tempfile.TemporaryDirectory() as folder:
            binary = Path(folder) / 'promemon-node'
            self.nodes['frontend'].download_file(
                local_file_path=str(binary),
                remote_file_path=self.runtime_info['node'],
            )
            for name in self.workers:
                self.remote_python(
                    name,
                    'from pathlib import Path; Path(' + repr(self.runtime_info['node']) + ").parent.mkdir(parents=True, exist_ok=True); print('RESULT_JSON={}')",
                )
                self.nodes[name].upload_file(
                    local_file_path=str(binary),
                    remote_file_path=self.runtime_info['node'],
                )
                self.remote_python(
                    name,
                    'from pathlib import Path; Path(' + repr(self.runtime_info['node']) + ").chmod(0o755); print('RESULT_JSON={}')",
                )
        print('Runtime ready:', self.runtime_info['build_id'], flush=True)

    def preflight(self):
        """Record software identity and confirm exporter inventory, space and sudo access."""
        self.metadata = {name: self.service(name, 'preflight') for name in self.nodes}
        if len({m['llama_commit'] for m in self.metadata.values()}) != 1:
            raise RuntimeError('llama.cpp revisions differ between VMs')
        (self.local / 'metadata.json').write_text(json.dumps(self.metadata, indent=2))
        for worker, inventory in self.metadata['frontend']['worker_inventory'].items():
            print(
                '{}: {} time series; {} CPU/memory, {} other'.format(
                    worker,
                    inventory['time_series'],
                    inventory['cpu_memory_priority1_series'],
                    inventory['other_priority5_series'],
                ),
            )
        print('Preflight passed. No services have been restarted yet.')
        return self.metadata

    def make_plan(self):
        """Construct the seeded, rotated 60-phase schedule used by the notebook."""
        plan = []
        rng = random.Random(self.parameters.order_seed)
        initial_order = list(self.parameters.modes)
        rng.shuffle(initial_order)
        for block in range(self.parameters.blocks):
            intervals = list(self.parameters.intervals)
            if block:
                rng.shuffle(intervals)
            for interval_index, interval in enumerate(intervals):
                shift = (block + interval_index) % len(initial_order)
                order = initial_order[shift:] + initial_order[:shift]
                for position, mode in enumerate(order):
                    milliseconds = round(interval * 1000)
                    phase_id = f'b{block + 1}-t{milliseconds}-p{position + 1}-{mode}'
                    profile = 'cpu_memory' if mode == 'promemon_priority' else 'all1'
                    plan.append(
                        dict(
                            mode=mode,
                            block=block + 1,
                            position=position + 1,
                            phase_id=phase_id,
                            directory=self.remote + '/' + phase_id,
                            priority_profile=profile,
                            priority_rules=self.parameters.priority_profiles[profile],
                            workers=self.workers,
                            frontend_ip=self.addresses['frontend'],
                            chain=self.chain,
                            prompts=self.parameters.prompts,
                            output_tokens=self.parameters.output_tokens,
                            requests_per_phase=self.parameters.minimum_requests,
                            minimum_measure_seconds=self.parameters.minimum_measure_seconds,
                            warmup_seconds=self.parameters.warmup_seconds,
                            scrape_interval_seconds=interval,
                            coarse_check_interval_seconds=interval * 5,
                            interval_ms=milliseconds,
                            delta_ms=round(milliseconds / 4),
                            epsilon_window_samples=math.ceil(self.parameters.epsilon_window_seconds / interval),
                            epsilon_fraction=self.parameters.alpha,
                        ),
                    )
        return plan

    def save_manifest(self, plan):
        """Record the exact plan, runtime, configuration and software identity."""
        manifest = dict(
            run_id=self.run_id,
            slice=self.slice_name,
            chain=self.chain,
            worker_ips=list(self.workers.values()),
            remote=self.remote,
            service=self.service_path,
            plan=plan,
            metadata=self.metadata,
            runtime=self.runtime_info,
            epsilon_window_seconds=self.parameters.epsilon_window_seconds,
            epsilon_fraction=self.parameters.alpha,
            priority_profiles=self.parameters.priority_profiles,
            rpc_debug=False,
            bandwidth_cap_added=False,
            monitoring_client='prometheus',
            prometheus_version='3.16.0',
            keep_tsdb=self.parameters.keep_tsdb,
            interpretation='Receiver silent slots describe missing passive feedback, not metric error or lost updates.',
        )
        (self.local / 'manifest.json').write_text(json.dumps(manifest, indent=2))
        (self.local / 'recovery.txt').write_text(
            'Run parameters and phase order are recorded in manifest.json.\n' + 'Remote results: ' + self.remote + '\n',
        )

    def start_workload(self):
        """Restart inference/RPC once per sweep and install monitoring byte counters."""
        self.stop_promemon()
        self.service('frontend', 'stop_phase')
        self.service('frontend', 'stop_inference')
        for name in self.workers:
            self.service(name, 'stop_rpc')
        for name in self.workers:
            self.service(name, 'start_rpc')
        self.service('frontend', 'wait_rpc')
        self.service('frontend', 'start_inference')
        self.service('frontend', 'wait_inference')
        print('Inference ready; RPC debug logging off.', flush=True)
        self.service(
            'frontend',
            'meter_install',
            chain=self.chain,
            worker_ips=list(self.workers.values()),
        )

    def run_phase(self, config):
        """Start the selected monitoring path, measure, save, then stop Prometheus."""
        self.stop_promemon()
        if config['mode'].startswith('promemon'):
            for name in ['frontend', *self.workers]:
                self.service(
                    name,
                    'start_promemon',
                    phase_id=config['phase_id'],
                    epsilon_window=config['epsilon_window_samples'],
                    epsilon_fraction=self.parameters.alpha,
                    priority_rules=config['priority_rules'],
                    interval_ms=config['interval_ms'],
                    delta_ms=config['delta_ms'],
                )
        if config['mode'] != 'none':
            self.service(
                'frontend',
                'start_prometheus',
                phase_id=config['phase_id'],
                mode=config['mode'],
                scrape_interval_seconds=config['scrape_interval_seconds'],
            )
        print('\nStarting', config['phase_id'], flush=True)
        result = self.launch_phase(config)
        self.results.append(result)
        (self.local / (config['phase_id'] + '.json')).write_text(json.dumps(result, indent=2))
        self.save_results()
        if result.get('measurement_seconds'):
            med = statistics.median((r['elapsed_seconds'] for r in result['requests']))
            rate = result['monitoring_network']['ip_bytes_per_second']
            label = 'HEALTHY' if result['valid'] else 'UNHEALTHY—RETAINED'
            print(f'  SAVED {label}: {med:.3f} s/request; {rate / 1024:.2f} KiB/s', flush=True)
        else:
            print('  SAVED FAILED POINT:', result.get('error'), flush=True)
        if not result['valid']:
            print('  Details:', result.get('error') or result.get('invalid_reasons'), flush=True)
        self.service('frontend', 'stop_prometheus')
        if not self.parameters.keep_tsdb and config['mode'] != 'none':
            self.service('frontend', 'cleanup_tsdb', phase_id=config['phase_id'])
        if config['mode'] == 'none' and result['status'] == 'failed':
            raise RuntimeError('Inference-only baseline failed; inspect saved results before continuing')
        return result

    def export(self):
        """Export all phase/request records, health flags and feedback/scrape counters."""
        phase_rows, request_rows, feedback_rows, scrape_rows = ([], [], [], [])
        for result in self.results:
            c = result['config']
            common = dict(
                phase_id=c['phase_id'],
                block=c['block'],
                mode=c['mode'],
                interval_seconds=c['scrape_interval_seconds'],
            )
            requests = result.get('requests', [])
            decode = [r['decode_tokens_per_second'] for r in requests if r.get('decode_tokens_per_second') is not None]
            network = result.get('monitoring_network', {})
            phase_rows.append(
                dict(
                    **common,
                    priority_profile=c['priority_profile'],
                    alpha=c['epsilon_fraction'],
                    epsilon_window_samples=c['epsilon_window_samples'],
                    coarse_check_interval_seconds=c['coarse_check_interval_seconds'] if c['mode'] == 'promemon_priority' else None,
                    measurement_valid=result.get('valid', False),
                    status=result['status'],
                    error=result.get('error') or '; '.join(result.get('invalid_reasons', [])),
                    requests=len(requests),
                    measured_seconds=result.get('measurement_seconds'),
                    median_latency_s=statistics.median((r['elapsed_seconds'] for r in requests)) if requests else None,
                    median_decode_tokens_s=statistics.median(decode) if decode else None,
                    monitoring_KiB_s=network.get('ip_bytes_per_second', 0) / 1024 if network else None,
                    monitoring_ip_bytes=network.get('ip_bytes'),
                    monitoring_packets=network.get('packets'),
                    scrape_failures=result.get('scrape_failures'),
                    scrape_cadence_gaps=result.get('scrape_cadence_gaps'),
                ),
            )
            for request in requests:
                request_rows.append(
                    dict(
                        **common,
                        request_index=request['request_index'],
                        prompt_index=request['prompt_index'],
                        elapsed_seconds=request['elapsed_seconds'],
                        output_tokens=request['output_tokens'],
                        decode_tokens_per_second=request.get('decode_tokens_per_second'),
                    ),
                )
            coverage = result.get('bundle_coverage', {}).get('per_worker', {})
            for worker, data in coverage.items():
                feedback_rows.append(
                    dict(**common, worker=worker, **data, **result.get('agent_counter_deltas', {}).get(worker, {})),
                )
            for series in result.get('prometheus_audit', {}).get('raw_series', []):
                for timestamp, value in series['values']:
                    scrape_rows.append(
                        dict(
                            **common,
                            metric=series['metric']['__name__'],
                            instance=series['metric']['instance'],
                            timestamp_unix=timestamp,
                            value=value,
                            inside_measurement=result['measurement_start_unix'] <= timestamp <= result['measurement_end_unix'],
                        ),
                    )
        for filename, data in [
            ('phase_summary.csv', phase_rows),
            ('request_timings.csv', request_rows),
            ('passive_feedback.csv', feedback_rows),
            ('scrape_history.csv', scrape_rows),
        ]:
            if data:
                fields = list(dict.fromkeys((key for row in data for key in row)))
                with (self.local / filename).open('w', newline='') as f:
                    writer = csv.DictWriter(f, fieldnames=fields)
                    writer.writeheader()
                    writer.writerows(data)
        (self.local / 'summary.json').write_text(json.dumps(phase_rows, indent=2))
        return phase_rows

    def save_results(self):
        """Atomically persist completed phases before remote cleanup."""
        path = self.local / 'all_results.json'
        temporary = path.with_suffix('.json.tmp')
        temporary.write_text(json.dumps(self.results, indent=2))
        temporary.replace(path)
