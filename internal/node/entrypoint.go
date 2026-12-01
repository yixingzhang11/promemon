package node

import pipConfig "github.com/AlbinHal/prometheus-in-practice/internal/pipcfg"

// Start is the normal entrypoint used when launching from CLI.
func Start() {
	// Add nodeProxyOpt if we wish
	cfg := createConfigFromArgs()
	np := newNodeProxy(cfg)
	np.ToString()
	np.Run()
}

func Spawn(pipConfig *pipConfig.PipConfigText, nodeAddress string, targetAddress string) {
	cfg := createConfigFromPipCfg(pipConfig)
	// Need additional unique parameters not found in pipcfg file
	cfg.runCfgOpts(withNodeServerAddress(nodeAddress),
		withScrapeTarget(targetAddress))
	np := newNodeProxy(cfg)
	np.ToString()
	np.Run()
}
