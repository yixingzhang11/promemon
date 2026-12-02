"""Build an isolated Promemon runtime: millisecond timer + lightweight experiment counters.

Original checkout/binaries are never overwritten. No exact metric values are recorded.
"""
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys

BASE = Path('/home/ubuntu/promemon-monitoring')
IMPORT = 'github.com/AlbinHal/prometheus-in-practice/internal/experimentstats'

GO_STATS = r'''
package experimentstats

import (
    "encoding/json"
    "log"
    "net"
    "net/http"
    "os"
    "sync"
    "time"
)

type UpdateEvent struct {
    Host string `json:"host"`
    Round int `json:"round"`
    ReceivedUnixNs int64 `json:"received_unix_ns"`
    AppliedUnixNs int64 `json:"applied_unix_ns"`
    MetricUpdates int `json:"metric_updates"`
}
type Snapshot struct {
    SnapshotUnixNs int64 `json:"snapshot_unix_ns"`
    CollectionAttempts uint64 `json:"collection_attempts"`
    CollectionSuccess uint64 `json:"collection_success"`
    CollectionFailures uint64 `json:"collection_failures"`
    CollectionTotalNs int64 `json:"collection_total_ns"`
    CollectionMaxNs int64 `json:"collection_max_ns"`
    ModelRounds uint64 `json:"model_rounds"`
    ModelTotalNs int64 `json:"model_total_ns"`
    ModelMaxNs int64 `json:"model_max_ns"`
    ModelOverruns uint64 `json:"model_overruns"`
    SendSuccess uint64 `json:"send_success"`
    SendFailures uint64 `json:"send_failures"`
    Events []UpdateEvent `json:"events"`
    EventOverflow uint64 `json:"event_overflow"`
}
var mu sync.Mutex
var state Snapshot

func Collection(start time.Time, success bool) {
    elapsed := time.Since(start).Nanoseconds()
    mu.Lock(); defer mu.Unlock()
    state.CollectionAttempts++
    if success { state.CollectionSuccess++ } else { state.CollectionFailures++ }
    state.CollectionTotalNs += elapsed
    if elapsed > state.CollectionMaxNs { state.CollectionMaxNs = elapsed }
}
func Model(start time.Time, intervalMs int) {
    elapsed := time.Since(start).Nanoseconds()
    mu.Lock(); defer mu.Unlock()
    state.ModelRounds++; state.ModelTotalNs += elapsed
    if elapsed > state.ModelMaxNs { state.ModelMaxNs = elapsed }
    if elapsed > int64(intervalMs)*int64(time.Millisecond) { state.ModelOverruns++ }
}
func Sent(success bool) {
    mu.Lock(); defer mu.Unlock()
    if success { state.SendSuccess++ } else { state.SendFailures++ }
}
func Update(host string, round int, count int, received time.Time) {
    event := UpdateEvent{host, round, received.UnixNano(), time.Now().UnixNano(), count}
    mu.Lock(); defer mu.Unlock()
    if len(state.Events) < 100000 {
        state.Events = append(state.Events, event)
    } else { state.EventOverflow++ }
}
func Handle(w http.ResponseWriter, r *http.Request) {
    mu.Lock()
    copy := state
    copy.Events = append([]UpdateEvent(nil), state.Events...)
    mu.Unlock()
    copy.SnapshotUnixNs = time.Now().UnixNano()
    w.Header().Set("Content-Type", "application/json")
    _ = json.NewEncoder(w).Encode(copy)
}
func StartAgent() {
    address := os.Getenv("PROMEMON_EXPERIMENT_STATS_ADDR")
    if address == "" { return }
    listener, err := net.Listen("tcp", address)
    if err != nil { log.Fatal(err) }
    mux := http.NewServeMux()
    mux.HandleFunc("GET /experiment/stats", Handle)
    go func() { _ = http.Serve(listener, mux) }()
}
'''


def replace_once(text, old, new, filename):
    if text.count(old) != 1:
        raise RuntimeError(f'{filename}: expected one occurrence of {old!r}; source differs from the expected Promemon checkout')
    return text.replace(old, new, 1)


def patch_source(root):
    def edit(relative, replacements, add_import=False):
        p = root / relative
        text = p.read_text()
        if add_import:
            text = replace_once(text, 'import (', 'import (\n\t"' + IMPORT + '"', relative)
        for old, new in replacements:
            text = replace_once(text, old, new, relative)
        p.write_text(text)
    edit('internal/node/nodeproxy.go', [
        ('scrapeInterval      int', 'scrapeInterval      int\n\tscrapeIntervalMs    int'),
        ('flag.Parse()', 'intervalMsFlag := flag.Int("interval-ms", 0, "Scrape period in milliseconds; overrides -interval")\n\tflag.Parse()\n\tintervalMs := *intervalMsFlag\n\tif intervalMs == 0 { intervalMs = *scrapeIntervalFlag * 1000 }\n\tif intervalMs <= 0 { log.Fatal("interval-ms must be positive") }'),
        ('scrapeInterval:      *scrapeIntervalFlag,', 'scrapeInterval:      *scrapeIntervalFlag,\n\t\tscrapeIntervalMs: intervalMs,'),
        ('func newNodeProxy(cfg config) (np *nodeProxy) {', 'func newNodeProxy(cfg config) (np *nodeProxy) {\n\tif cfg.scrapeIntervalMs == 0 { cfg.scrapeIntervalMs = cfg.scrapeInterval * 1000 }\n\tif cfg.delta < 0 || cfg.delta >= cfg.scrapeIntervalMs { log.Fatal("delta must be nonnegative and below interval-ms") }'),
        ('func (np *nodeProxy) Run() {', 'func (np *nodeProxy) Run() {\n\texperimentstats.StartAgent()'),
        ('Level:           charmlog.DebugLevel,', 'Level:           charmlog.WarnLevel,'),
        ('fmt.Println("SCRAPE INTERVAL: ", np.Cfg.scrapeInterval)',
         'fmt.Println("SCRAPE INTERVAL (ms): ", np.Cfg.scrapeIntervalMs)'),
    ], True)
    edit('internal/node/handlers.go', [
        ('time.Millisecond * time.Duration(np.Cfg.scrapeInterval*1000-np.Cfg.delta)',
         'time.Millisecond * time.Duration(np.Cfg.scrapeIntervalMs-np.Cfg.delta)'),
    ])
    edit('internal/node/scraper.go', [
        ('time.Duration(np.Cfg.scrapeInterval) * time.Second', 'time.Duration(np.Cfg.scrapeIntervalMs) * time.Millisecond'),
        ('func (np *nodeProxy) ScrapeEndpoint() ([]byte, error) {',
         'func (np *nodeProxy) ScrapeEndpoint() ([]byte, error) {\n\tstarted := time.Now()\n\tsucceeded := false\n\tdefer func() { experimentstats.Collection(started, succeeded) }()'),
        ('np.State.MonitoringRound++', 'np.State.MonitoringRound++\n\tsucceeded = err == nil && res.StatusCode == http.StatusOK'),
        ('func (np *nodeProxy) runModels(scrapeData []byte) {',
         'func (np *nodeProxy) runModels(scrapeData []byte) {\n\tstarted := time.Now()\n\tdefer func() { experimentstats.Model(started, np.Cfg.scrapeIntervalMs) }()'),
        ('if err := np.Srv.SendWithConn(np.ServerConn, proto.Addr(np.Cfg.proxyServerAddress), updateMessage, proto.CMetricUpdate); err != nil {',
         'err := np.Srv.SendWithConn(np.ServerConn, proto.Addr(np.Cfg.proxyServerAddress), updateMessage, proto.CMetricUpdate)\n\t\texperimentstats.Sent(err == nil)\n\t\tif err != nil {'),
    ], True)
    p = root / 'internal/node/scraper.go'
    p.write_text(p.read_text().replace('import (', 'import (\n\t"net/http"', 1))
    edit('internal/server/serverproxy.go', [
        ('mux.HandleFunc("GET /metrics", sp.handlePrometheusScrape)',
         'mux.HandleFunc("GET /metrics", sp.handlePrometheusScrape)\n\tmux.HandleFunc("GET /experiment/stats", experimentstats.Handle)'),
        ('Level:           charmlog.DebugLevel,', 'Level:           charmlog.WarnLevel,'),
    ], True)
    edit('internal/server/handlers.go', [
        ('sp.Log.Info("[METRICUPDATE] from ", "node", nodeAddr.Host())',
         'received := time.Now()\n\tsp.Log.Info("[METRICUPDATE] from ", "node", nodeAddr.Host())'),
        ('sp.numMsg++', 'sp.numMsg++\n\texperimentstats.Update(nodeAddr.Host(), jsonData.MonitoringRound, len(jsonData.Updates), received)'),
        ('target.TestOutput.WriteTimeOfUpdate(int(jsonData.MonitoringRound), time.Now().Format(time.StampMicro))',
         '// Experiment: no per-round diagnostic file writes.'),
        ('target.TestOutput.AddMetricToBuffer(int(target.MonitoringRound), target.Metrics[i].Name+target.Metrics[i].Metrics[j].LabelsString, predicted)',
         '// Experiment: do not log individual predicted values.'),
        ('target.TestOutput.WriteToOutputFileFromBuffer()', '// Experiment: no predicted-value file flush.'),
    ], True)
    edit('internal/metrics/metric_conversion.go', [
        ('fmt.Println(string(jsonPayload))', '// Experiment: do not print every collected metric value.'),
    ])
    path = root / 'internal/experimentstats'
    path.mkdir()
    (path / 'stats.go').write_text(GO_STATS)


def prepare(base=BASE):
    base = Path(base)
    status_path = base / 'experiment1-runtime-status.json'
    def status(**data):
        temp = status_path.with_suffix('.tmp')
        temp.write_text(json.dumps(data, indent=2))
        temp.replace(status_path)
    try:
        source = base / 'promemon-src'
        source_files = [source / 'go.mod', source / 'go.sum']
        source_files += sorted((source / 'internal').rglob('*.go')) + sorted((source / 'cmd').rglob('*.go'))
        digest = hashlib.sha256(Path(__file__).read_bytes())
        for p in source_files:
            digest.update(str(p.relative_to(source)).encode())
            digest.update(p.read_bytes())
        build_id = digest.hexdigest()[:20]
        destination = base / 'experiment1-runtime' / build_id
        manifest_path = destination / 'runtime.json'
        if manifest_path.exists() and all((destination / ('promemon-' + n)).is_file() for n in ('node', 'server')):
            result = json.loads(manifest_path.read_text())
            status(state='ready', **result)
            return result
        destination.mkdir(parents=True, exist_ok=True)
        tree = destination / 'source'
        if tree.exists():
            shutil.rmtree(tree)
        tree.mkdir()
        for filename in ('go.mod', 'go.sum'):
            shutil.copyfile(source / filename, tree / filename)
        for directory in ('cmd', 'internal'):
            shutil.copytree(source / directory, tree / directory)
        status(state='running', stage='patching isolated source')
        patch_source(tree)
        go = base / 'go/bin/go'
        gofmt = base / 'go/bin/gofmt'
        patched = [tree / f for f in ('internal/node/nodeproxy.go', 'internal/node/handlers.go',
                   'internal/node/scraper.go', 'internal/server/serverproxy.go', 'internal/server/handlers.go',
                   'internal/metrics/metric_conversion.go', 'internal/experimentstats/stats.go')]
        subprocess.check_call([str(gofmt), '-w', *map(str, patched)])
        env = dict(os.environ, CGO_ENABLED='0', GOMAXPROCS='2')
        for part in ('node', 'server'):
            status(state='running', stage='building ' + part)
            subprocess.check_call([str(go), 'build', '-p', '2', '-o', str(destination / ('promemon-' + part)),
                                   './cmd/' + part], cwd=tree, env=env)
        result = dict(build_id=build_id, node=str(destination / 'promemon-node'),
                      server=str(destination / 'promemon-server'), source_sha256=digest.hexdigest(),
                      millisecond_timer=True, lightweight_stats=True, per_metric_diagnostic_logging=False)
        manifest_path.write_text(json.dumps(result, indent=2))
        status(state='ready', **result)
        return result
    except BaseException as error:
        status(state='failed', error=repr(error))
        raise


if __name__ == '__main__':
    prepare()
