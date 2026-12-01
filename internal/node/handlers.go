package node

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"time"

	"github.com/AlbinHal/prometheus-in-practice/internal/metrics"
	"github.com/AlbinHal/prometheus-in-practice/internal/proto"
	"github.com/shamaton/msgpack/v2"
)

func (np *nodeProxy) handleConnectionUDP(data []byte, addr proto.Addr) {
	b := bytes.NewBuffer(data)
	np.GetInitialized(b)
}

func (np *nodeProxy) handleConnectionTCP(conn net.Conn) {
	np.GetInitialized(conn)
	if err := conn.Close(); err != nil {
		fmt.Printf("handleConnectionTCP: fail on close\n")
	}
}

func (np *nodeProxy) GetInitialized(r io.Reader) {
	np.Log.Info("Hello world")
	//fmt.Println(addr.String())
	np.Log.Info("[NEW INIT]")
	msg, err := proto.Decode(r)
	if err != nil {
		np.Log.Error("[INIT] Error reading body", "err", err)
	}
	var jsonData proto.MsgNodeInit
	fmt.Println(string(msg.Payload))
	err2 := msgpack.Unmarshal(msg.Payload, &jsonData)
	if err2 != nil {
		np.Log.Error("[INIT] Invalid JSON", "err", err2)
	} else {
		np.Log.Infof("RECEIVED: LENGTH: %d, MSGTYPE: %d, Payload: %s\n", msg.Length, msg.MsgType, jsonData.TimeStamp)
		np.State.TimeStart = jsonData.TimeStamp.Add(time.Millisecond * time.Duration(np.Cfg.scrapeInterval*1000-np.Cfg.delta))
		np.Log.Info("[INIT] Starting scrape at", "TimeStart", np.State.TimeStart)
		// Read metrics and store in map[string]*models.Model
		np.State.Initialized <- true
	}
}

// Could also be placed in scraper.go, but keeping it here since
// it is called when receiving nodeInit
func (np *nodeProxy) ScrapeAndInitializeMetrics() {
	data, err := np.ScrapeEndpoint()
	if err != nil {
		np.Log.Error("Failed to scrape endpoint.", "err", err)
		return
	}
	// For each PromMetric in data, create entry in models-map
	group, err := metrics.ByteArrayToMetric(data)
	if err != nil {
		np.Log.Error("Error on byte array to metric conversion.", "err", err)
	}
	for _, ms := range group {
		// No support for histograms and summaries
		if ms.Type != "GAUGE" && ms.Type != "COUNTER" && ms.Type != "UNTYPED" {
			continue
		}
		for _, m := range ms.Metrics {
			//model := models.NewPLA(8)
			name := ms.Name + metrics.FormatLabels(m.Labels)
			mc := NewModelContext(np.Cfg.dynEpsBufferSize, np.Cfg.dynamicEps, 0, np.Cfg.epsilonPercentage, int(np.Cfg.modelBufferSize), np.Cfg.defaultModel, multiplierFor(np.Priority, name))
			mc.AddValToCache(m.GetValue())
			mc.UpdateModelContext(0)
			np.Models[name] = mc
		}
	}
	// Sanity check to see if they are pointers or not.
	msg := &proto.MsgCMetricInit{
		Payload: data,
	}
	//err = np.Srv.Send(proto.Addr(np.Cfg.proxyServerAddress), msg, proto.MetricInit)
	conn, err := np.Srv.Dial(proto.Addr(np.Cfg.proxyServerAddress))
	np.ServerConn = conn
	err = np.Srv.SendWithConn(np.ServerConn, proto.Addr(np.Cfg.proxyServerAddress), msg, proto.MetricInit)
	fmt.Println("Sent metricinit to ", np.Cfg.proxyServerAddress)
	if err != nil {
		np.Log.Error("Failed to send metrics to server", "err", err)
		np.Log.Errorf("Address: %s\n", np.Cfg.proxyServerAddress)
		return
	}
}
