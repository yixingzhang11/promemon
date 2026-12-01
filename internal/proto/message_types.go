package proto

import "time"

type Message interface {
	SetDefault()
}
type MsgType int

const (
	NodeInit MsgType = iota
	MetricInit
	CMetricUpdate
)

// Init message sent from server to node
type MsgNodeInit struct {
	TimeStamp       time.Time `msgpack:"ts"`
	MonitoringRound uint64    `msgpack:"mr"`
}

func (msg *MsgNodeInit) SetDefault() {
	msg.MonitoringRound = 0
	msg.TimeStamp = time.Now()
}

// Init message sent from node to server
type MsgCMetricInit struct {
	Payload []byte `msgpack:"pl"` // Raw metrics in bytearray form
}

type ValueUpdate struct {
	Payload         []byte `msgpack:"pl"`
	MonitoringRound uint64 `msgpack:"mr"`
}

// Update message which server side receives
type MsgCMetricUpdate struct {
	Updates         []MetricUpdate `msgpack:"up"`
	MonitoringRound int            `msgpack:"mr"`
}

type MetricUpdate struct {
	Name  string    `msgpack:"n"`
	Cache []float64 `msgpack:"c"`
}

func (msg *ValueUpdate) SetDefault() *ValueUpdate {
	return &ValueUpdate{
		Payload:         []byte{},
		MonitoringRound: 0,
	}
}
