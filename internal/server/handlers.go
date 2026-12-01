package server

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/AlbinHal/prometheus-in-practice/internal/metrics"
	"github.com/AlbinHal/prometheus-in-practice/internal/proto"
	"github.com/shamaton/msgpack/v2"
)

func (sp *ServerProxy) handlePrometheusScrape(w http.ResponseWriter, req *http.Request) {
	logger.Info("[NEW SCRAPE]", "from (Prometheus)", req.RemoteAddr, "seeking", req.URL.String())
	targetAddr := proto.ToAddr(req.URL.Host)
	if target, ok := sp.TargetHandler.Get(targetAddr.Host()); !ok {
		// Send post w/ timestamp
		if err := sp.InitializeNode(w, targetAddr); err != nil {
			sp.Log.Error("[NODE INIT]Error occured while initializing node. ", "err", err)
		}
	} else {
		target.MonitoringRound++
		if target.IsWarmedup {
			// Predict metrics before responding to Prometheus
			sp.PredictAndUpdateMetrics(target)

			payload, err := metrics.PrometheusMetricsToByteArray(target.Metrics)
			if err != nil {
				sp.Log.Error("Failed to convert target metrics to bytearray.", "err", err)
			}
			_, err = io.Copy(w, bytes.NewReader(payload))
			if err != nil {
				sp.Log.Error("[GET] Error occured when sending metrics to Prometheus.", "err", err)
			} else {
				logger.Infof("[GET] Metrics from %s uploaded to Prometheus", targetAddr.Host())
				logger.Info("─────────────── [NEW ROUND] ───────────────", "host", targetAddr.Host(), "round", target.MonitoringRound)
			}
		} else {
			w.WriteHeader(http.StatusOK)
			fmt.Println("Target is currently warming up!")
		}
	}
}

func (sp *ServerProxy) handleMetricUpdate(msg *proto.ProtoMessage, nodeAddr proto.Addr) {

	sp.Log.Info("[METRICUPDATE] from ", "node", nodeAddr.Host())
	var jsonData proto.MsgCMetricUpdate
	if err := msgpack.Unmarshal(msg.Payload, &jsonData); err != nil {
		logger.Error("[METRICUPDATE] Error parsing json", "err", err)
		return
	}
	target, ok := sp.TargetHandler.Get(nodeAddr.Host())
	if !ok {
		logger.Error("[METRICUPDATE] No entry in TargetHandler.", "err")
	}
	for _, update := range jsonData.Updates {
		//fmt.Println("NAME: ", update.Name, " CACHE: ", update.Cache)
		for i := 0; i < len(target.Metrics); i++ {
			ms := &target.Metrics[i]

			if strings.Split(update.Name, "{")[0] == ms.Name {
				for i := range ms.Metrics {
					if "{"+strings.Split(update.Name, "{")[1] == ms.Metrics[i].LabelsString {
						ms.Metrics[i].Model.UpdateModel(jsonData.MonitoringRound, update.Cache) //indexing on 0 - handle only 1st value in list of submetrics
						ms.Metrics[i].Model.SetUpdated(true)
					}
				}
			}
		}
	}

	target.TestOutput.WriteTimeOfUpdate(int(jsonData.MonitoringRound), time.Now().Format(time.StampMicro))

	if !target.LoggedToSniffer {
		sp.TestOutput.BufferSnifferTarget(nodeAddr.Host(), time.Now().Format(time.RFC3339))
		target.LoggedToSniffer = true
	}

	target.IsWarmedup = true
	// Track number of received metricupdates (Q)
	sp.numMsg++
}

// after initialisation of node is done, receive metric init from it, containing prometheus data - use this to learn contents of data
func (sp *ServerProxy) handleMetricInit(msg *proto.ProtoMessage, nodeAddr proto.Addr) {
	sp.Log.Infof("New metric init from %s\n", nodeAddr.Host())
	var msgs proto.MsgCMetricInit
	if err := msgpack.Unmarshal(msg.Payload, &msgs); err != nil {
		sp.Log.Error("Failed to unmarshal MsgCMetricInit.", "err", err)
	}
	ms, err := metrics.ByteArrayToMetric(msgs.Payload)
	if err != nil {
		sp.Log.Error("Failed to convert byte array to metrics.", "err", err)
	}
	nodeState, ok := sp.TargetHandler.Get(nodeAddr.Host())
	if !ok {
		sp.Log.Errorf("No targethandler entry for node %s, skipping\n", nodeAddr.Host())
		return
	}
	warmups := []bool{}
	for i := 0; i < len(ms); i++ {
		for j := 0; j < len(ms[i].Metrics); j++ {
			model := sp.cfg.Model(0, sp.cfg.ModelBufferSize)
			model.UpdateModel(0, []float64{ms[i].Metrics[j].GetValue()})
			ms[i].Metrics[j].Model = model
			ms[i].Metrics[j].LabelsString = metrics.FormatLabels(ms[i].Metrics[j].Labels)
			warmups = append(warmups, model.IsWarmingUp(int(nodeState.MonitoringRound)))
		}
	}
	nodeState.MonitoringRound++
	nodeState.IsWarmedup = slices.Contains(warmups, false)
	nodeState.Metrics = ms
}

// upon first prometheus scrape directed toward certain node, initialise that node by adding its IP to targethandler
func (sp *ServerProxy) InitializeNode(w http.ResponseWriter, ip proto.Addr) error {
	initMsg := &proto.MsgNodeInit{
		MonitoringRound: 0,
		TimeStamp:       time.Now(),
	}
	if err := sp.Srv.Send(proto.Addr(ip.TranslateToProxyPort()), initMsg, proto.NodeInit); err != nil {
		w.WriteHeader(404)
		return fmt.Errorf("[NODE INIT] Error on node init. : %w\n", err)
	} else {
		sp.TargetHandler.AddTarget(ip.Host())
		sp.Log.Info("[NODE INIT] Successfully initialized node at ", "address", ip.Host())
	}
	return nil
}


// target 是函数传入的参数，*TargetState是target的类型，TargetState是一个自定义的结构体，定义了Metrics，MonitoringRound等属性，* 代表指针，对target的操作会直接生效在原对象
func (sp *ServerProxy) PredictAndUpdateMetrics(target *TargetState) {
	for i := 0; i < len(target.Metrics); i++ {
		if target.Metrics[i].Type != "GAUGE" && target.Metrics[i].Type != "COUNTER" && target.Metrics[i].Type != "UNTYPED" {
		continue
	}
		for j := 0; j < len(target.Metrics[i].Metrics); j++ {
			model := target.Metrics[i].Metrics[j].Model
			// if model == nil {
			// 	fmt.Println("Aboow")
			// }
			predicted := model.PredictValue(int(target.MonitoringRound))
			// target.TestOutput.AddMetricToBuffer(predicted, target.Metrics[i].Name)
			target.TestOutput.AddMetricToBuffer(int(target.MonitoringRound), target.Metrics[i].Name+target.Metrics[i].Metrics[j].LabelsString, predicted)
			str := strconv.FormatFloat(predicted, 'f', -1, 64)
			target.Metrics[i].Metrics[j].Value = str
		}
	}
	target.TestOutput.WriteToOutputFileFromBuffer()
}

func (sp *ServerProxy) handleConnectionTCP(conn net.Conn) {
	defer conn.Close()
	nodeAddr := proto.ToAddr(conn.RemoteAddr().String())
	for {
		if err := sp.handleConnection(conn, nodeAddr); err != nil {
			return
		}
	}
}

func (sp *ServerProxy) handleConnectionUDP(data []byte, nodeAddr proto.Addr) {
	b := bytes.NewBuffer(data)
	sp.handleConnection(b, nodeAddr)
}

func (sp *ServerProxy) handleConnection(r io.Reader, nodeAddr proto.Addr) error {
	msg, err := proto.Decode(r)
	if err != nil {
		sp.Log.Errorf("handleConnection() failed to decode: %v", err)
		return err
	}
	switch proto.MsgType(msg.MsgType) {
	case proto.MetricInit:
		sp.handleMetricInit(msg, nodeAddr)
	case proto.CMetricUpdate:
		sp.handleMetricUpdate(msg, nodeAddr)
	}
	return nil
}
