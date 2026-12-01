package test

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/csv"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/AlbinHal/prometheus-in-practice/internal/metrics"
	charmlog "github.com/charmbracelet/log"
)

const httpAddr = "127.0.0.1:8080"

type testClientOpts func(*TestClient)
type TestClient struct {
	Index        int
	colStart     int
	numberOfCols int
	HttpAddr     string
	Dataset      string
	Data         [][]string
	Metric       []metrics.PrometheusMetric
}

var logger = charmlog.NewWithOptions(os.Stdout, charmlog.Options{
	ReportCaller:    true,
	ReportTimestamp: true,
	TimeFormat:      time.Kitchen,
	Prefix:          "TestClient",
	Level:           charmlog.ErrorLevel,
})

func createTestClientFromArgs() *TestClient {
	httpAddrFlag := flag.String("addr", httpAddr, "The address to which the testclient will bind HTTP to")
	datasetName := flag.String("dataset", "ericsson", "The dataset to use, e.g \"ericsson\"...etc")
	colStartFlag := flag.Int("col_start", 0, "Which dataset column index to fetch data on")
	numberOfColsFlag := flag.Int("col_num", 1, "How many columns to expose")
	flag.Parse()
	tc := &TestClient{
		Index:        0,
		colStart:     *colStartFlag,
		numberOfCols: *numberOfColsFlag,
		HttpAddr:     *httpAddrFlag,
		Dataset:      *datasetName,
		Metric:       make([]metrics.PrometheusMetric, 0),
	}
	err := tc.parseDataSetColumn()
	if err != nil {
		logger.Fatalf("Fatal error: %v\n", err)
	}

	return tc
}

func createTestClientFromOptions(opts ...testClientOpts) *TestClient {
	tc := &TestClient{
		colStart:     0,
		numberOfCols: 1,
		HttpAddr:     httpAddr,
		Dataset:      "ericsson",
		Metric:       make([]metrics.PrometheusMetric, 0),
	}
	for _, opt := range opts {
		opt(tc)
	}
	err := tc.parseDataSetColumn()
	if err != nil {
		logger.Fatalf("Fatal error: %v\n", err)
	}

	return tc
}

func withColumns(start int, n int) testClientOpts {
	return func(tc *TestClient) {
		tc.colStart = start
		tc.numberOfCols = n
	}
}

func withHTTPAddr(addr string) testClientOpts {
	return func(tc *TestClient) {
		tc.HttpAddr = addr
	}
}

func withDataset(dataset string) testClientOpts {
	return func(tc *TestClient) {
		tc.Dataset = dataset
	}
}

func (tc *TestClient) Run() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	logger.Info("[START] Initialising client...")
	for i := tc.colStart; i < tc.colStart+tc.numberOfCols; i++ {
		m := metrics.PrometheusMetric{
			Name: fmt.Sprintf("Metric%d", i),
			Help: "PiP TestClient",
			Type: "gauge",
			Metrics: []metrics.MetricData{
				metrics.MetricData{
					Labels: map[string]string{
						"Type": "first",
					},
					Value: "0.0",
				},
			},
		}
		tc.Metric = append(tc.Metric, m)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /metrics", tc.handleRequest)
	httpServer := &http.Server{
		Addr:    tc.HttpAddr,
		Handler: mux,
	}
	go func() {
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Fatal("Failed initialising client", "err", err, "address", tc.HttpAddr)
		}
	}()
	fmt.Printf("Listening on %s\nDataset: %s\nColumn: %d to %d\n", tc.HttpAddr, tc.Dataset, tc.colStart, tc.colStart+tc.numberOfCols-1)
	<-ctx.Done()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(ctx); err != nil {
		logger.Fatal("Failed shutting down client http listener", "err", err)
	} else {
		logger.Info("Client exited successfully")
	}

}

func getDatasetPath(name string) (path string) {
	base := os.Getenv("DATASETS_PATH")
	if base == "" {
		// We are running testclient natively
		base = "../../datasets"
	}
	switch name {
	case "ericsson":
		path = filepath.Join(base, "ericsson/cpu.csv")
	case "intel":
		path = filepath.Join(base, "intelLab/temp.csv")
	case "intel15":
		path = filepath.Join(base, "intelLab/dataset_intellab15.csv")
	case "ucr":
		path = filepath.Join(base, "ucr/power.csv")
	default:
		panic("No datasets with that name")
	}
	return
}

func (tc *TestClient) parseDataSetColumn() error {
	path := getDatasetPath(tc.Dataset)
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("failed opening dataset %s: %w", tc.Dataset, err)
	}
	defer file.Close()
	reader := csv.NewReader(file)
	records, err := reader.ReadAll()
	if err != nil {
		return fmt.Errorf("failed reading dataset %s: %w", tc.Dataset, err)
	}
	for col := range tc.numberOfCols {
		var column []string
		for i := range records {
			column = append(column, records[i][tc.colStart+col])
		}
		tc.Data = append(tc.Data, column)
	}
	records = nil

	return nil
}

func (tc *TestClient) handleRequest(w http.ResponseWriter, req *http.Request) {
	switch req.Method {
	case "":
		fallthrough
	case "GET":
		logger.Info("[NEW GET]", "from (node proxy)", req.RemoteAddr, "seeking", req.URL.String())
		// send new value each GET request
		for i := 0; i < tc.numberOfCols; i++ {
			tc.Metric[i].Metrics[0].Value = tc.Data[i][tc.Index]
		}
		tc.Index++
		var metricPayload []byte
		for _, metric := range tc.Metric {
			b, err := metric.MetricToBytearray()
			if err != nil {
				logger.Errorf("De sket sig, stanger av")
				return
			}
			metricPayload = append(metricPayload, b...)
		}

		var buf bytes.Buffer
		enc := req.Header.Get("Accept-Encoding")
		if enc == "gzip" && tc.numberOfCols > 1 {
			gzipw := gzip.NewWriter(&buf)
			gzipw.Write(metricPayload)
			_ = gzipw.Close()
			w.Header().Set("Content-Encoding", "gzip")
			w.Header().Set("Content-Type", "text/plain")
		} else {
			buf.Write(metricPayload)
		}

		_, err := io.Copy(w, &buf)

		if err == nil {
			logger.Info("[GET] Metrics sent to node proxy with", "index", tc.Index)
		}

		return
	}
}
