package pipcfg

import (
	"encoding/json"
	"os"

	"github.com/charmbracelet/log"
)

// To be read in from pipconfig.json
type PipConfigText struct {
	Model             string  `json:"model"`
	ModelBufferSize   uint16  `json:"model_buffer_size"`
	DynamicEpsilon    bool    `json:"dynamic_epsilon"`
	DynamicEpsilonBuffer int  `json:"dynamic_epsilon_buffer"`
	EpsilonPercentage float64 `json:"epsilon_percentage"`
	Delta			  int     `json:"delta"`
	Protocol          string  `json:"protocol"`
	Dataset           string  `json:"dataset"`
	MetricsPerNode    uint16  `json:"metrics_per_node"`
	NumNodes          uint16  `json:"num_nodes"`
	ScrapeInterval    uint8   `json:"scrape_interval"`

}

func PrintExamplePipConfigFile() {
	// Get path environment variable
	configPath := os.Getenv("PIP_CONFIG_PATH")
	if configPath == "" {
		log.Error("PIP_CONFIG_PATH environment variable not set, exiting")
		os.Exit(1)
	}
	// Create/Truncate config file
	f, err := os.Create(configPath)
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	cfg := PipConfigText{
		Model:             "pla",
		ModelBufferSize:   8,
		DynamicEpsilon:    true,
		DynamicEpsilonBuffer: 1000,
		EpsilonPercentage: 0.05,
		Delta:			   100,
		Protocol:          "tcp",
		Dataset:           "ericsson",
		MetricsPerNode:    1,
		NumNodes:          1,
		ScrapeInterval:    1,

	}
	b, err := json.Marshal(&cfg)
	if err != nil {
		log.Fatal(err)
	}
	_, err = f.Write(b)
}

func ReadPipConfigFile() (*PipConfigText, error) {
	configPath := os.Getenv("PIP_CONFIG_PATH")
	if configPath == "" {
		log.Error("PIP_CONFIG_PATH environment variable not set, exiting")
	}
	f, err := os.Open(configPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	cfg := PipConfigText{}
	err = json.NewDecoder(f).Decode(&cfg)
	if err != nil {
		return nil, err
	}
	return &cfg, nil
}

func (pipcfg *PipConfigText) ToString() {
	return
}
