package metrics

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	dto "github.com/prometheus/client_model/go"
	"github.com/prometheus/prom2json"
)

const FILE = "metrics"

// Move error handling to upper layer functions, only return errors atp.
func ParseMetrics(path string) ([]byte, error) {
	var input io.Reader
	var err error
	if input, err = os.Open(path); err != nil {
		return nil, fmt.Errorf("ParseMetrics: Failed to open file : %w\n", err)
	}
	mfChan := make(chan *dto.MetricFamily, 1024)
	if input != nil {
		if err := prom2json.ParseReader(input, mfChan); err != nil {
			return nil, fmt.Errorf("ParseMetrics: Error parsing file: %w\n", err)
		}
	}
	result := []*prom2json.Family{}
	for mf := range mfChan {
		result = append(result, prom2json.NewFamily(mf))
	}
	jsonText, err := json.Marshal(result)
	if err != nil {
		//return nil, errors.New("ParseMetrics: Error marshalling json: " + err.Error())
		return nil, fmt.Errorf("ParseMetrics: Error marshalling json : %w\n", err)
	}
	return jsonText, nil
}

func ParseMetricsFromByteArray(data []byte) ([]byte, error) {
	input := bytes.NewReader(data)
	mfChan := make(chan *dto.MetricFamily, 1024)
	if input != nil {
		if err := prom2json.ParseReader(input, mfChan); err != nil {
			return nil, fmt.Errorf("ParseMetrics: Error parsing file: %w\n", err)
		}
	}
	result := []*prom2json.Family{}
	for mf := range mfChan {
		result = append(result, prom2json.NewFamily(mf))
	}
	jsonText, err := json.Marshal(result)
	if err != nil {
		//return nil, errors.New("ParseMetrics: Error marshalling json: " + err.Error())
		return nil, fmt.Errorf("ParseMetrics: Error marshalling json : %w\n", err)
	}
	return jsonText, nil
}

// Wrap errors and return
func TextToMetric(path string) ([]PrometheusMetric, error) {
	raw, err := ParseMetrics(path)
	if err != nil {
		return nil, fmt.Errorf("TextToMetric: Failed to parse metrics from path %s: %w\n", path, err)
	}
	var metrics []PrometheusMetric
	if err := json.Unmarshal(raw, &metrics); err != nil {
		return nil, fmt.Errorf("TextToMetric: Failed to unmarshal json: %w\n", err)
	}
	return metrics, nil
}

func ByteArrayToMetric(array []byte) ([]PrometheusMetric, error) {
	metrics := []PrometheusMetric{}
	jsonPayload, err := ParseMetricsFromByteArray(array)
	if err != nil {
		return nil, fmt.Errorf("failed to convert byte array to json: %w", err)
	}
	fmt.Println(string(jsonPayload))
	if err := json.Unmarshal(jsonPayload, &metrics); err != nil {
		return nil, fmt.Errorf("TextToMetric: Failed to unmarshal json: %w\n", err)
	}
	return metrics, nil
}

func (metric *PrometheusMetric) MetricToBytearray() ([]byte, error) {
	sb := strings.Builder{}
	sb.WriteString(fmt.Sprintf("# HELP %s %s\n", metric.Name, metric.Help))
	sb.WriteString(fmt.Sprintf("# TYPE %s %s\n", metric.Name, strings.ToLower(metric.Type)))
	for _, md := range metric.Metrics {
		sb.WriteString(metric.Name)
		if len(md.Labels) > 0 {
			sb.WriteByte('{')
			i := 0
			for label, value := range md.Labels {
				sb.WriteString(fmt.Sprintf("%s=\"%s\"", label, value))
				i++
				if i == len(md.Labels) {
					break
				}
				sb.WriteByte(',')
			}
			sb.WriteByte('}')
		}
		sb.WriteString(fmt.Sprintf(" %s\n", md.Value))
	}
	return []byte(sb.String()), nil
}

func PrometheusMetricsToByteArray(metrics []PrometheusMetric) ([]byte, error) {
	payload := []byte{}
	for _, metric := range metrics {
		metricBytes, err := metric.MetricToBytearray()
		if err != nil {
			return nil, fmt.Errorf("prommetricstobytearray: %w, err")
		}
		payload = append(payload, metricBytes...)
	}
	return payload, nil
}
