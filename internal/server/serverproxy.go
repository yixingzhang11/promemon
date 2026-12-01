package server

/*
Contains functions that concerns the creation, configuration and execution of the
ServerProxy backbone type.
*/
import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"time"

	"github.com/AlbinHal/prometheus-in-practice/internal/models"
	"github.com/AlbinHal/prometheus-in-practice/internal/pipcfg"
	"github.com/AlbinHal/prometheus-in-practice/internal/proto"
	"github.com/AlbinHal/prometheus-in-practice/internal/utils"
	charmlog "github.com/charmbracelet/log"
)

// Used unless the user specifies them through cli arguments, see createConfiguration
const (
	DEFAULT_HTTP_PORT = "127.0.0.100:8081"
	DefaultTcpudpAddr = "127.0.0.100:7777"
	DEFAULT_NODE_PORT = ":5050"
)

type ServerProxy struct {
	HttpServer    *http.Server
	Srv           proto.Protocol
	TargetHandler *TargetHandler
	Storage       *utils.StorageHandler
	Log           *charmlog.Logger
	cfg           cfg
	numMsg        int // for communication ratio
	TestOutput    utils.OutputWriter
}

type cfg struct {
	HttpPort        string // prometheus来抓取的http端口
	TcpPort         string // 节点和服务器之间通信用的tcp端口
	NodePort        string //节点默认监听端口
	ServerType      string // TCP/UDP
	TestOutput      string
	Model           models.ModelGenerator
	ModelBufferSize int
}

var logger = charmlog.NewWithOptions(os.Stdout, charmlog.Options{
	ReportCaller:    true,
	ReportTimestamp: true,
	TimeFormat:      time.StampMicro,
	Prefix:          "ProxyC",
	Level:           charmlog.DebugLevel,
})

type ServerProxyOption func(*ServerProxy)

func createConfigurationFromArgs() (cfg, []ServerProxyOption) {
	httpPortFlag := flag.String("http-port", DEFAULT_HTTP_PORT, "What port the HTTP listener should bind to.")
	tcpUdpAddrFlag := flag.String("tcpudp-addr", DefaultTcpudpAddr, "What (local) address the TCP/UDP listener should bind to.")
	nodePortFlag := flag.String("targetport", DEFAULT_NODE_PORT, "What port the nodes are listening on")
	udpFlag := flag.Bool("udp", false, "Use UDP over TCP for inter-proxy communication")
	nativeFlag := flag.Bool("native", false, "Run natively instead of in a docker environment.")
	flag.Parse()

	var testOutputPath string
	if *nativeFlag {
		testOutputPath = "../../test/testoutput"
	} else {
		testOutputPath = "output"
	}
	fmt.Println(testOutputPath)

	cfg := cfg{
		HttpPort:   *httpPortFlag,
		TcpPort:    *tcpUdpAddrFlag,
		NodePort:   *nodePortFlag,
		TestOutput: testOutputPath,
	}

	opts := []ServerProxyOption{
		withServerType(*udpFlag, proto.ToAddr(*tcpUdpAddrFlag)),
		withHTTPServer(),
	}

	return cfg, opts
}

// Handles eventual flags passed by the user, stores in an opts and returns it.
func createConfigurationFromPipCfg(pipConfig pipcfg.PipConfigText) (cfg, []ServerProxyOption) {
	model, err := models.GetModelGenerator(pipConfig.Model)
	if err != nil {
		logger.Fatal(err)
	}

	httpPort := DEFAULT_HTTP_PORT
	v := os.Getenv("SERVER_HTTP_ADDR")
	if v != "" {
		httpPort = v
	}

	tcpPort := DefaultTcpudpAddr
	p := os.Getenv("SERVER_TCPUDP_ADDR")
	if p != "" {
		tcpPort = p
	}

	cfg := cfg{
		HttpPort:        httpPort,
		TcpPort:         tcpPort,
		NodePort:        DEFAULT_NODE_PORT,
		TestOutput:      "output",
		Model:           model,
		ModelBufferSize: int(pipConfig.ModelBufferSize),
		ServerType:      pipConfig.Protocol,
	}
	isUdp := pipConfig.Protocol == "udp"

	opts := []ServerProxyOption{
		withServerType(isUdp, proto.Addr(cfg.TcpPort)),
		withHTTPServer(),
	}

	return cfg, opts
}

/*
Parses argument flags, saves the options in a struct cfg.
This struct contains all the various addresses needed.
Returns new ServerProxy, the backbone of the server component.
*/

//一个普通的函数，常见一个新的ServerProxy对象，返回一个指针（所以未来调用方就可以直接操作这个对象），*ServerProxy就是函数的返回值类型
func NewServerProxy(config cfg, opts []ServerProxyOption) *ServerProxy {
	// &是取地址符号，表示返回一个ServerProxy对象的指针，声明并初始化一个新的变量sp
	sp := &ServerProxy{
		Log: logger,
		TargetHandler: &TargetHandler{
			Targets:        make(map[string]*TargetState),
			mutex:          sync.Mutex{},
			testOutputPath: config.TestOutput,
		},
		cfg:        config,
		TestOutput: utils.NewTestOutputWriter(false, config.TestOutput, "commratio"), // for comm ratio
	}
	for _, opt := range opts {
		opt(sp)
	}
	return sp
}

/*
These functions return functions that modify a *ServerProxy's state
This results in a clearer configuration logic and avoids having to put configuration
logic in the Run() method. Usually they would be supplied as arguments to NewServerProxy.
But I figured that handling them together with the flag parsing might be simpler if we
realize we need some other flag and made that createConfigurations responsibility instead.
*/
func withServerType(isUDP bool, bindAddr proto.Addr) ServerProxyOption {
	return func(sp *ServerProxy) {
		var srv proto.Protocol
		var err error
		if isUDP {
			srv, err = proto.NewUDPServer(bindAddr, sp.handleConnectionUDP)
			sp.cfg.ServerType = "UDP"
		} else {
			srv, err = proto.NewTCPServer(bindAddr, sp.handleConnectionTCP)
			sp.cfg.ServerType = "TCP"
		}
		if err != nil {
			sp.Log.Fatal("Failed to create interproxy listener. Exiting...", "err", err)
		}
		sp.Srv = srv
	}
}

func withHTTPServer() ServerProxyOption {
	return func(sp *ServerProxy) {
		mux := http.NewServeMux()
		mux.HandleFunc("GET /metrics", sp.handlePrometheusScrape)
		sp.HttpServer = &http.Server{
			Addr:    sp.cfg.HttpPort,
			Handler: mux,
		}
	}
}

func (sp *ServerProxy) Run() {
	// To handle graceful shutdown and signal catching
	var wg sync.WaitGroup
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt)
	sp.Srv.StartServer()
	// Allows us to not use a switch case in one giant handles
	wg.Go(func() {
		if err := sp.HttpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			sp.Log.Fatal("[INIT]Failed starting HTTP server.", "err", err)
		}
	})
	sp.Log.Info("[INIT] Started HTTP server on ", "address", sp.cfg.HttpPort)
	// Wait for SIGTERM
	<-stop
	sp.Srv.StopServer()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// Gracefully exit the HTTP listener routine
	if err := sp.HttpServer.Shutdown(ctx); err != nil {
		logger.Warn("[SHUTDOWN] Shutdown failed!", "err", err)
	} else {
		logger.Info("[SHUTDOWN] Server shutdown successful!")
	}
	wg.Wait()
	sp.TestOutput.WriteSnifferTargets()
	sp.TestOutput.WriteUpdateMessages(sp.numMsg, sp.TargetHandler.GetBaselineNumMsg())
	logger.Info("[SHUTDOWN] Server proxy shut down gracefully!")
}

func (sp *ServerProxy) ToString() {
	fmt.Println("HELLO FROM SERVER PROXY:")
	fmt.Println("TRANSMISSION PROTOCOL: ", sp.cfg.ServerType)
	fmt.Println("HTTP BIND ON: ", sp.cfg.HttpPort)
	fmt.Println(sp.cfg.ServerType, " BIND ON: ", sp.cfg.TcpPort)
	fmt.Println("NODE PORT: ", sp.cfg.NodePort)
}
