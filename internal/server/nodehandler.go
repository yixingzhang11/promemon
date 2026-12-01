package server

import (
	"sync"

	"github.com/AlbinHal/prometheus-in-practice/internal/metrics"
	"github.com/AlbinHal/prometheus-in-practice/internal/utils"
)

type TargetHandler struct {
	Targets        map[string]*TargetState
	mutex          sync.Mutex
	testOutputPath string
}

type TargetState struct {
	Address         string //Ip address of node
	TestOutput      utils.OutputWriter
	Metrics         []metrics.PrometheusMetric
	MonitoringRound uint64
	IsWarmedup      bool
	LoggedToSniffer bool
}

func (th *TargetHandler) Get(ip string) (entry *TargetState, ok bool) {
	th.mutex.Lock()
	defer th.mutex.Unlock()
	entry, ok = th.Targets[ip]
	return entry, ok
}

func (th *TargetHandler) GetBaselineNumMsg() int {
	th.mutex.Lock()
	defer th.mutex.Unlock()
	rounds := 0
	for _, ts := range th.Targets {
		rounds += int(ts.MonitoringRound)
	}
	return rounds

}

func (th *TargetHandler) AddTarget(ip string) {
	// Initialize a target with a default TargetState
	th.mutex.Lock()
	defer th.mutex.Unlock()
	th.Targets[ip] = &TargetState{
		Address:         ip,
		TestOutput:      utils.NewTestOutputWriter(false, th.testOutputPath, ip),
		Metrics:         []metrics.PrometheusMetric{},
		MonitoringRound: 0,
		IsWarmedup:      false,
		LoggedToSniffer: false,
	}
}

func (th *TargetHandler) IncMonitoringRound(ip string) {
	th.mutex.Lock()
	defer th.mutex.Unlock()
	entry, ok := th.Targets[ip]
	if ok == true {
		entry.MonitoringRound++
	}
}
