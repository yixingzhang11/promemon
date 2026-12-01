package node

import (
	"context"
	"fmt"
	"io"
	"math"
	"sync"
	"time"

	"github.com/AlbinHal/prometheus-in-practice/internal/metrics"
	"github.com/AlbinHal/prometheus-in-practice/internal/proto"
)

// runModels is called

func (np *nodeProxy) startScrapeLoop(ctx context.Context, wg *sync.WaitGroup) {
	time.Sleep(time.Until(np.State.TimeStart))
	np.Log.Debugf("Tick at %s running models", time.Now().Format(time.StampMicro))
	data, err := np.ScrapeEndpoint()
	if err != nil {
		np.Log.Error("Error occured while scraping!", "err", err)
	}
	np.runModels(data)
	ticker := time.NewTicker(time.Duration(np.Cfg.scrapeInterval) * time.Second)
	wg.Go(func() {
		for {
			select {
			case <-ctx.Done():
				fmt.Println("Startscrapeloop, ctx done")
				return
			case t := <-ticker.C:
				np.Log.Debugf("Tick at %s running models", t.Format(time.StampMicro))
				data, err := np.ScrapeEndpoint()
				if err != nil {
					np.Log.Error("Error occured while scraping!", "err", err)
					continue
				}
				np.runModels(data)
			}
		}
	})
	<-ctx.Done()
	ticker.Stop()
}

// ScrapeEndpoint issues a GET request to <scrapetarget>/metrics and returns the data.
func (np *nodeProxy) ScrapeEndpoint() ([]byte, error) {
	// Write to latencyfile
	// np.TestOutput.WriteTimeOfUpdate(int(np.State.MonitoringRound)+1, time.Now().Format(time.StampMicro))
	requestURL := fmt.Sprintf("http://%s", np.Cfg.scrapeTargetAddress)
	res, err := np.HTTPClient.Get(requestURL + "/metrics")
	if err != nil {
		return nil, fmt.Errorf("[SCRAPE]: Error on GET request to %s : %w\n", requestURL, err)
	}
	defer res.Body.Close()
	payload, err := io.ReadAll(res.Body)
	if err != nil {
		logger.Error("[SCRAPE] Error parsing request body")
	}
	np.State.MonitoringRound++
	return payload, nil
}

func (np *nodeProxy) runModels(scrapeData []byte) {
	newMetrics, err := metrics.ByteArrayToMetric(scrapeData)
	if err != nil {
		// If error on conversion, do not run models.
		np.Log.Error("runModels(): Error converting data to metrics.", "err", err)

		return
	}
	if len(newMetrics) < 1 {
		np.Log.Error("runModels(): No values in metrics, returning.")

		return
	}
	updateMessage := &proto.MsgCMetricUpdate{
		Updates:         []proto.MetricUpdate{},
		MonitoringRound: int(np.State.MonitoringRound),
	}
	// Loop through every new metric
	round := int(np.State.MonitoringRound)
	sendValues := false
	for _, newMetric := range newMetrics {
		if newMetric.Type != "GAUGE" && newMetric.Type != "COUNTER" && newMetric.Type != "UNTYPED" {
			continue
		}
		for _, m := range newMetric.Metrics {
			// Get corresponding model for the new metric
			trueVal := m.GetValue()
			name := newMetric.Name + metrics.FormatLabels(m.Labels)
			mc, ok := np.Models[name]
			if !ok {
				np.Log.Errorf("No modelcontext entry for metric \"%s\"\n", newMetric.Name)
				continue
			}
			// WARMUP
			if mc.Model.IsWarmingUp(round) {
				mc.AddValToCache(trueVal)
				//mc.UpdateModelContext(round)
				if !mc.Model.IsWarmingUp(round + 1) {
					// Add new message to updateMessage
					mc.UpdateModelContext(round)
					// np.TestOutput.AddMetricToBuffer(trueVal, newMetric.Name)
					// np.TestOutput.AddMetricToBuffer(round, name, trueVal)
					updateMessage.Updates = append(updateMessage.Updates, mc.Model.GenerateMessage(name, mc.cache.GetList()))
					sendValues = true
				}
			} else {
				// np.TestOutput.AddMetricToBuffer(round, name, trueVal)
				// STANDALONE
				if round%mc.multiplier != 0 {
					mc.AddValToCache(trueVal)
					continue
				}
				predicted := mc.Model.PredictValue(round)
				//fmt.Printf("ROUND: %d REAL: %f, PREDICTED: %f\n", round, trueVal, predicted)
				if math.Abs(trueVal-predicted) > mc.Model.GetEps() {
					mc.AddValToCache(trueVal)
					mc.UpdateModelContext(int(np.State.MonitoringRound))
					updateMessage.Updates = append(updateMessage.Updates, mc.Model.GenerateMessage(name, mc.cache.GetList()))
					sendValues = true
				} else {
					mc.AddValToCache(trueVal)
				}
			}
		}
	}
	// np.TestOutput.WriteToOutputFileFromBuffer()
	if sendValues {
		np.Log.Info("THRESHOLD: EXCEEDED")
		if err := np.Srv.SendWithConn(np.ServerConn, proto.Addr(np.Cfg.proxyServerAddress), updateMessage, proto.CMetricUpdate); err != nil {
			np.Log.Error("Failed to send to server.", "err", err)
		}
	} else {
		np.Log.Info("THRESHOLD: OK / WARMUP")
		np.Log.Info("─────────────── [NEW ROUND] ───────────────", "round", np.State.MonitoringRound)
	}
}
