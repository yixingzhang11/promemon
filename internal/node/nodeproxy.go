package node

/*
	Contains functions and types that concerns the configuration, creation and
	execution of the NodeProxy type.
*/
import (
	"context"
	"flag" //用来解析命令行参数
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/AlbinHal/prometheus-in-practice/internal/models"
	"github.com/AlbinHal/prometheus-in-practice/internal/pipcfg"
	"github.com/AlbinHal/prometheus-in-practice/internal/proto"
	"github.com/AlbinHal/prometheus-in-practice/internal/utils"
	charmlog "github.com/charmbracelet/log"
)

const (
	defaultDynEpsBufferSize      int     = 100
	defaultModelBufferSize       int     = 8
	defaultDelta                 int     = 250
	defaultScrapeInterval        int     = 5
	defaultTargetAddress         string  = "localhost:8080"
	defaultProxyServerAddressTCP string  = "127.0.0.100:7777"
	defaultNodeServerAddressTCP  string  = "127.0.0.1:5050" // TODO: RENAME!!!
	defaultTestOutputPath        string  = "output"
	defaultModel                 string  = "pla"
	defaultEpsilonPercentage     float64 = 0.1
)

type configOpt func(*config)

// nodeState tracks the node's volatile state.
type nodeState struct {
	MonitoringRound uint64
	Initialized     chan bool
	TimeStart       time.Time
}

// config contains static configuration parameters.
type config struct {
	delta               int
	scrapeInterval      int
	modelBufferSize     uint16
	epsilonPercentage   float64
	dynEpsBufferSize    int
	defaultModel        models.ModelGenerator
	dynamicEps          bool
	scrapeTargetAddress string
	proxyServerAddress  string
	nodeServerAddress   proto.Addr
	serverProtocol      string
	testOutputPath      string
	priorityConfigPath  string
}

// nodeProxy is the main orchestrator of the node's logic
type nodeProxy struct {
	Models     map[string]*ModelContext
	TestOutput utils.OutputWriter
	HTTPClient *http.Client
	Srv        proto.Protocol
	State      nodeState
	ServerConn *net.Conn
	Cfg        config
	Log        *charmlog.Logger
	Priority   []priorityRule
}

var logger = charmlog.NewWithOptions(os.Stdout, charmlog.Options{
	ReportCaller:    true,
	ReportTimestamp: true,
	TimeFormat:      time.StampMicro,
	Prefix:          "ProxyN",
	Level:           charmlog.DebugLevel,
})

// createConfig parses cli arguments and returns a config with the passed parameters
func createConfigFromArgs() config {
	deltaFlag := flag.Int("delta", defaultDelta, "Time in milliseconds to scrape before Prometheus")
	scrapeIntervalFlag := flag.Int("interval", defaultScrapeInterval, "Time to wait between scrapes")
	scrapeTargetFlag := flag.String("target", defaultTargetAddress, "The address of the scrape target")
	proxyServerFlag := flag.String("proxyserver", defaultProxyServerAddressTCP, "The address of the proxy server")
	nodeServerFlag := flag.String("node", defaultNodeServerAddressTCP, "The address which the TCP/UDP listener will bind to")
	udpFlag := flag.Bool("udp", false, "Use UDP instead of TCP")
	nativeFlag := flag.Bool("native", false, "Run natively instead of in a docker environment")
	dynamicEpsFlag := flag.Bool("dynamic", true, "Calculate epsilon dynamically")
	modelFlag := flag.String("model", defaultModel, "The prediction model to use")
	modelBufferSizeFlag := flag.Int("buffer", defaultModelBufferSize, "The size of the model buffer")
	epsilonPercentageFlag := flag.Float64("epsilon-percentage", defaultEpsilonPercentage, "Epsilon percentage")
	dynEpsBufferFlag := flag.Int("dyn-eps-buffer", defaultDynEpsBufferSize, "Dynamic epsilon buffer size")
	priorityConfigFlag := flag.String("priority-config", "", "Path to JSON file of [{Pattern,Multiplier}] priority rules")

	flag.Parse()

	model, err := models.GetModelGenerator(*modelFlag)
	if err != nil {
		log.Fatal(err)
	}
	var protoString string
	if *udpFlag {
		protoString = "udp"
	} else {
		protoString = "tcp"
	}

	var testOutputPath string
	if *nativeFlag {
		testOutputPath = "../../test/testoutput"
	} else {
		testOutputPath = "output"
	}

	return config{
		dynamicEps:          *dynamicEpsFlag,
		delta:               *deltaFlag,
		scrapeInterval:      *scrapeIntervalFlag,
		scrapeTargetAddress: *scrapeTargetFlag,
		proxyServerAddress:  *proxyServerFlag,
		nodeServerAddress:   proto.ToAddr(*nodeServerFlag),
		serverProtocol:      protoString,
		testOutputPath:      testOutputPath,
		defaultModel:        model,
		modelBufferSize:     uint16(*modelBufferSizeFlag),
		epsilonPercentage:   *epsilonPercentageFlag,
		dynEpsBufferSize:    *dynEpsBufferFlag,
		priorityConfigPath:  *priorityConfigFlag,
	}
}

// Used in nodespawner testing
func createConfigFromPipCfg(pipConfig *pipcfg.PipConfigText) config {
	model, err := models.GetModelGenerator(pipConfig.Model)
	if err != nil {
		logger.Fatal(err)
	}
	cfg := config{
		delta:              pipConfig.Delta,
		scrapeInterval:     int(pipConfig.ScrapeInterval),
		modelBufferSize:    uint16(pipConfig.ModelBufferSize),
		dynEpsBufferSize:   pipConfig.DynamicEpsilonBuffer,
		epsilonPercentage:  pipConfig.EpsilonPercentage,
		defaultModel:       model,
		dynamicEps:         pipConfig.DynamicEpsilon,
		proxyServerAddress: defaultProxyServerAddressTCP,
		serverProtocol:     pipConfig.Protocol,
		testOutputPath:     defaultTestOutputPath,
	}

	return cfg
}

func (cfg *config) runCfgOpts(opts ...configOpt) {
	for _, opt := range opts {
		opt(cfg)
	}
}

func createConfigFromOpts(opts ...configOpt) config {
	cfg := config{
		dynamicEps:          true,
		delta:               defaultDelta,
		scrapeInterval:      defaultScrapeInterval,
		scrapeTargetAddress: defaultTargetAddress,
		proxyServerAddress:  defaultProxyServerAddressTCP,
		nodeServerAddress:   proto.ToAddr(defaultNodeServerAddressTCP),
		testOutputPath:      defaultTestOutputPath,
	}
	for _, opt := range opts {
		opt(&cfg)
	}

	return cfg
}

func withDelta(delta int) configOpt {
	return func(cfg *config) {
		cfg.delta = delta
	}
}

func withScrapeInterval(scrapeInterval int) configOpt {
	return func(cfg *config) {
		cfg.scrapeInterval = scrapeInterval
	}
}

func withScrapeTarget(scrapeTarget string) configOpt {
	return func(cfg *config) {
		cfg.scrapeTargetAddress = scrapeTarget
	}
}
func withNodeServerAddress(nodeServerAddress string) configOpt {
	return func(cfg *config) {
		cfg.nodeServerAddress = proto.ToAddr(nodeServerAddress)
	}
}

func withServerProtocol(serverProtocol string) configOpt {
	sp := strings.ToLower(serverProtocol)
	if sp != "tcp" && sp != "udp" {
		log.Fatalf("ServerProtocol must be tcp, udp. %v not accepted", serverProtocol)
	}
	return func(cfg *config) {
		cfg.serverProtocol = sp
	}
}

func newNodeProxy(cfg config) (np *nodeProxy) {
	var srv proto.Protocol
	var err error

	np = &nodeProxy{
		ServerConn: nil,
		Models:     make(map[string]*ModelContext),
		TestOutput: utils.NewTestOutputWriter(true, cfg.testOutputPath, cfg.nodeServerAddress.Host()),
		HTTPClient: &http.Client{Timeout: time.Second * 10},
		State:      nodeState{Initialized: make(chan bool, 1), MonitoringRound: 0},
		Cfg:        cfg,
		Log:        logger,
		Priority:   loadPriorityConfig(cfg.priorityConfigPath),
	}
	if cfg.serverProtocol == "tcp" {
		srv, err = proto.NewTCPServer(cfg.nodeServerAddress, np.handleConnectionTCP)
	} else {
		srv, err = proto.NewUDPServer(cfg.nodeServerAddress, np.handleConnectionUDP)
	}
	if err != nil {
		log.Fatal(err)
	}
	np.Srv = srv
	return
}

func (np *nodeProxy) Run() {
	np.Log.Info("Starting proxy server")
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM, syscall.SIGKILL)
	defer stop()
	var wg sync.WaitGroup
	np.Srv.StartServer()
	select {
	case <-ctx.Done():
	case <-np.State.Initialized:
		np.ScrapeAndInitializeMetrics()
		np.startScrapeLoop(ctx, &wg)
	}
	// Gracefully exit the TCP listener routine
	<-ctx.Done()
	np.Srv.StopServer()
	wg.Wait()
	np.Log.Info("[SHUTDOWN] All goroutines exited, shutting down...")
}

func (np *nodeProxy) ToString() {
	fmt.Println("NODE_PROXY:")
	fmt.Println("TRANSMISSION PROTOCOL: ", np.Cfg.serverProtocol)
	fmt.Println(np.Cfg.serverProtocol, " BIND ON: ", np.Cfg.nodeServerAddress)
	fmt.Println("SERVER PROXY ON: ", np.Cfg.proxyServerAddress)
	fmt.Println("SCRAPE INTERVAL: ", np.Cfg.scrapeInterval)
	fmt.Println("DYNAMIC EPSILON: ", np.Cfg.dynamicEps)
	fmt.Println("EPSILON PERCENTAGE: ", np.Cfg.epsilonPercentage)
}
