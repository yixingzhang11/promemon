package server

import (
	"log"

	"github.com/AlbinHal/prometheus-in-practice/internal/pipcfg"
)

func Start() {
	pipConfig, err := pipcfg.ReadPipConfigFile()
	if err != nil {
		log.Fatal(err)
	}
	cfg, opts := createConfigurationFromPipCfg(*pipConfig)
	sp := NewServerProxy(cfg, opts)
	sp.ToString()
	sp.Run()
}
