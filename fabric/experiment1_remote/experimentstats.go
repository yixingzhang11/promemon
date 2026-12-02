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
