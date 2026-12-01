package metrics

import (
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"

	"github.com/AlbinHal/prometheus-in-practice/internal/models"
)

type PrometheusMetric struct {
	Name    string       `json:"name"`
	Help    string       `json:"help"`
	Type    string       `json:"type"`
	Metrics []MetricData `json:"metrics"`
}

type MetricData struct {
	Labels       map[string]string `json:"labels"`
	Value        string            `json:"value"`
	Model        models.Model
	LabelsString string
}

func (m *MetricData) GetValue() float64 {
	val, err := strconv.ParseFloat(m.Value, 64)
	if err != nil {
		log.Println("Error on float conversion")
		return 0.0
	}
	return val
}

func FormatLabels(labels map[string]string) string {
	l := len(labels)
	if l == 0 {
		return "{}"
	}
	keys := make([]string, 0, l)
	for key := range labels {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	params := make([]string, 0, l)
	for _, key := range keys {
		params = append(params, fmt.Sprintf("%s=%s", key, labels[key]))
	}
	return "{" + strings.Join(params, ",") + "}"
}
