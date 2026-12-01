package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"sync"

	"github.com/AlbinHal/prometheus-in-practice/internal/node"
	"github.com/AlbinHal/prometheus-in-practice/internal/pipcfg"
	test "github.com/AlbinHal/prometheus-in-practice/test/testclient"
)

type ServiceDiscoveryEntry struct {
	Targets []string          `json:"targets"`
	Labels  map[string]string `json:"labels"`
}

func main() {
	var wg sync.WaitGroup
	pipConfig, err := pipcfg.ReadPipConfigFile()
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("Nodespawner, creating %d nodes", pipConfig.NumNodes)
	if err := writeServiceDiscoveryFile(generateServiceDiscovery(int(pipConfig.ScrapeInterval), int(pipConfig.NumNodes))); err != nil {
		log.Fatalf("Failed to write Service Discovery file: %v\n", err)
	}
	for i := 1; i <= int(pipConfig.NumNodes); i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			node.Spawn(pipConfig, getLocalAddress(i+1, 7777), getLocalAddress(i+1, 8080))
		}()
		go func() {
			defer wg.Done()
			test.Spawn(getLocalAddress(i+1, 8080), pipConfig.Dataset, (i-1)*int(pipConfig.MetricsPerNode), int(pipConfig.MetricsPerNode))
		}()
	}
	fmt.Printf("Spawned %d nodes\n", int(pipConfig.NumNodes))
	wg.Wait()
	fmt.Println("All nodes exited successfully!")
}

func getLocalAddress(i int, port int) string {
	return fmt.Sprintf("127.0.0.%d:%d", i, port)
}

func writeServiceDiscoveryFile(sd io.Reader) error {
	fp := os.Getenv("SERVICE_DISCOVERY_FILE")
	if fp == "" {
		return errors.New("missing environment variable SERVICE_DISCOVERY_FILE")
	}
	f, err := os.Create(fp)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(f, sd)

	return err
}
func generateServiceDiscovery(scrapeInterval int, numNodes int) io.Reader {
	var sds []ServiceDiscoveryEntry
	sd := ServiceDiscoveryEntry{
		Targets: make([]string, numNodes),
		Labels: map[string]string{
			"__scrape_interval__": fmt.Sprintf("%ds", scrapeInterval),
			"__scrape_timeout__":  fmt.Sprintf("%dms", 500),
		},
	}
	for i := 1; i <= numNodes; i++ {
		sd.Targets[i-1] = getLocalAddress(i+1, 8080)
	}
	sds = append(sds, sd)
	b, err := json.Marshal(&sds)
	if err != nil {
		log.Fatalf("Failed to marshal sd-entry: %v", err)
	}

	return bytes.NewReader(b)
}
