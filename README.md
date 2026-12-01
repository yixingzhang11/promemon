# Promemon

Code accompanying the paper **"Promemon: Getting More Monitoring for Less in Prometheus"**.

Promemon is a model-based proxy layer for **Prometheus** that reduces monitoring traffic between scrape targets and the Prometheus server.

Instead of shipping every sample on every scrape, a lightweight **node proxy** (*Promemon Agent* in the paper) next to each target fits a simple time-series model to the metrics and only sends an update when the real values drift too far from what the model predicts (more than a tolerance **ε**). On the Prometheus side, a **server proxy** (*Promemon Coordinator*) answers scrapes on Prometheus's behalf. It returns the real value when an update arrived, and a model prediction otherwise. Prometheus itself is unchanged: it simply scrapes through the server proxy using `proxy_url`.

```
 ┌──────────────┐  /metrics  ┌──────────────┐   TCP / UDP   ┌──────────────┐  HTTP proxy  ┌────────────┐
 │ Scrape target│ ─────────▶ │  Node proxy  │ ────────────▶ │ Server proxy │ ◀─────────── │ Prometheus │
 │ (exporter)   │            │ model + ε    │  only updates │ predict/serve│   scrapes    │            │
 └──────────────┘            └──────────────┘  when needed  └──────────────┘              └────────────┘
```

## Features

- **Models:** Piecewise Linear Approximation (`pla`) and Simple Approximation (`sa`). An LMS (least-mean-squares) model is a work in progress.
- **Dynamic ε:** the tolerance can adapt to the signal: `ε = p · (max − min)` over a sliding window of recent values.
- **Metric priority:** metrics matched by a priority rule are checked against ε every round; others only every *k*-th round (see `deploy/Federated_learning/priority.json`).
- **Transport:** TCP or UDP between node proxies and the server proxy.
- **Transparent to Prometheus:** plugs in via `proxy_url` + file-based service discovery.

## Requirements

- Go 1.25+
- Docker and Docker Compose (the containers use `network_mode: host`, so Linux is recommended)
- Optional: `tshark`, used by the test scripts to capture loopback traffic

## Placeholders

Paths that are specific to our machines are replaced by placeholders. Replace them before running the scripts:

| Placeholder | Meaning |
|---|---|
| `<PATH_TO_REPO>` | Absolute path of this repository on the coordinator machine |
| `<PI_WORKDIR>` | Working directory on each Raspberry Pi (holds the agent binary, `node_exporter`, the FL client and its Python venv) |

The Raspberry Pi scripts also use the IP addresses of our testbed (`192.168.50.10` for the coordinator, `192.168.50.12`–`.15` for the Pis); adjust them to your network.

## Datasets

Datasets are **not** included in this repository. The simulation replays the Ericsson dataset [1]; place it at `datasets/ericsson/cpu.csv` (one column per node). The test client also supports `geolife`, `intelLab` and `ucr` if the corresponding files are placed under `datasets/`.

## Quick start (simulation)

### 1. Create `pipconfig.json`

All components read their configuration from `pipconfig.json` in the repo root. It is git-ignored, so create it first:

```json
{
  "model": "pla",
  "model_buffer_size": 8,
  "dynamic_epsilon": true,
  "dynamic_epsilon_buffer": 1000,
  "epsilon_percentage": 0.05,
  "delta": 100,
  "protocol": "tcp",
  "dataset": "ericsson",
  "metrics_per_node": 1,
  "num_nodes": 1,
  "scrape_interval": 1
}
```

| Field | Description |
|---|---|
| `model` | Prediction model: `pla` or `sa` |
| `model_buffer_size` | Number of recent samples the model keeps in its cache |
| `dynamic_epsilon` | Compute ε dynamically from the recent value range |
| `dynamic_epsilon_buffer` | Window size (samples) used to compute the min/max range for dynamic ε |
| `epsilon_percentage` | Factor `p` in `ε = p · (max − min)` |
| `delta` | How many milliseconds before Prometheus's scrape the node proxy scrapes its target |
| `protocol` | Node ↔ server transport: `tcp` or `udp` |
| `dataset` | Dataset to replay: `ericsson`, `geolife`, `intelLab` or `ucr` |
| `metrics_per_node` | Number of dataset columns (metrics) served per node |
| `num_nodes` | Number of node proxies / test clients to spawn |
| `scrape_interval` | Prometheus scrape interval in seconds |

### 2. Start the system

```bash
docker compose up --build -d
```

This starts three containers:

| Container | What it runs |
|---|---|
| `nodes` | `cmd/nodespawner`: spawns `num_nodes` node proxies and test clients, and writes the Prometheus service-discovery file |
| `pipserver` | `cmd/server`: the server proxy |
| `prometheus` | `prom/prometheus` with `prometheusDocker.yml` |

Prometheus UI: <http://localhost:9090>

### 3. Stop gracefully

```bash
docker compose kill -s SIGINT
```

Sending `SIGINT` lets the proxies shut down cleanly and flush their output to `test/testoutput/`.

### Baseline (vanilla Prometheus)

To compare against vanilla Prometheus scraping the same test clients directly, with no proxies:

```bash
docker compose -f composeBaseline.yaml up --build -d
docker compose -f composeBaseline.yaml kill -s SIGINT
```

## Running components natively

Each component can also be run on its own outside Docker:

```bash
# Server proxy
go run ./cmd/server -native [-http-port 127.0.0.100:8081] [-tcpudp-addr 127.0.0.100:7777] [-udp]

# Node proxy
go run ./cmd/node -native -target localhost:8080 -proxyserver 127.0.0.100:7777 \
                  [-node 127.0.0.1:5050] [-interval 5] [-delta 250] [-udp] [-dynamic=true]

# Test client (serves dataset values as /metrics)
go run ./cmd/testclient

# Node spawner (reads pipconfig.json, spawns N nodes + test clients)
PIP_CONFIG_PATH=./pipconfig.json DATASETS_PATH=./datasets \
SERVICE_DISCOVERY_FILE=./test/testoutput/services.json go run ./cmd/nodespawner
```

Environment variables:

| Variable | Used by | Description |
|---|---|---|
| `PIP_CONFIG_PATH` | all | Path to `pipconfig.json` |
| `DATASETS_PATH` | nodespawner / testclient | Directory containing the datasets |
| `SERVICE_DISCOVERY_FILE` | nodespawner | Where to write the Prometheus `file_sd` targets file |

## Experiments in the paper

### Simulation on the Ericsson dataset (Fig. 3)

Runs on the Docker Compose setup above. The scripts in `test/` automate runs (run them from inside `test/`):

```bash
./startupBaseline.sh <duration_s> [-b]           # run the Prometheus baseline, capture traffic
./startup.sh <duration_s> <result_name> [-b]     # run the full system, capture traffic, collect outputs
```

`-b` rebuilds the Docker images first. `switchconfig.py <i>` copies the *i*-th entry of `configs.json` (a JSON array of pipconfig objects) into `pipconfig.json`.

### Federated learning on Raspberry Pis (Fig. 4)

Testbed: a coordinator machine (server proxy + Prometheus in Docker + Flower server) and four Raspberry Pi 400 nodes on Wi-Fi. Each Pi runs `node_exporter` and a node proxy. FL trains a two-layer MLP on FashionMNIST with [Flower](https://flower.ai) for ten rounds.

1. Build the binaries (from the repo root):
   ```bash
   go build -o server-mac ./cmd/server                       # coordinator
   GOOS=linux GOARCH=arm64 go build -o node-pi ./cmd/node    # Raspberry Pi agent
   ```
2. On each Pi, put the following into `<PI_WORKDIR>`: `node-pi`, a `node_exporter` binary, `deploy/pi-start.sh` (set `-node` to that Pi's IP), `deploy/pi_monitor.py`, `deploy/Federated_learning/priority.json` and `deploy/Federated_learning/fl_client.py`. Create a Python venv `<PI_WORKDIR>/fl` with `flwr`, `torch` and `torchvision`, and download FashionMNIST to `<PI_WORKDIR>/data`.
3. On the coordinator, create `pipconfig.json` in the repo root and install `flwr` for `fl_server.py`.

The four setups compared in the paper:

| Script (`deploy/Federated_learning/`) | Setup |
|---|---|
| `start_fl.sh` | FL alone, no monitoring |
| `start_prometheus.sh` | Vanilla Prometheus scraping `node_exporter` every second |
| `start_prometheus_pir.sh` | Tiered Prometheus: CPU/memory metrics every second, all others every five seconds |
| `start_prometheus_feddy.sh` | Promemon with metric priority |

`repeat_experiment.sh` runs all four setups ten times and appends the training times to log files under `deploy/Federated_learning/fl_results/` (create the directory first). The 1 Mbps per-device uplink limit is configured on the router, not by these scripts. `start_local_scrape.sh` and `start_simulated.sh` are auxiliary setups that are not reported in the paper.

### Inference on FABRIC (Fig. 5)

`fabric/test_experiment1.ipynb` documents and runs the higher-frequency monitoring experiment on a three-VM [FABRIC](https://fabric-testbed.net) slice (llama.cpp RPC inference across two workers). It assumes an existing slice and a FABRIC account configured for `fablib`; the notebook describes the testbed, the measurement protocol and the reported results.

## Project structure

```
.
├── cmd/
│   ├── server/        # Server proxy entry point
│   ├── node/          # Single node proxy entry point
│   ├── nodespawner/   # Spawns N node proxies + test clients for experiments
│   └── testclient/    # Standalone test client (dataset → /metrics)
├── internal/
│   ├── server/        # Server proxy: Prometheus scrape handling, prediction, node handling
│   ├── node/          # Node proxy: scrape loop, model context, dynamic ε, metric priority
│   ├── models/        # Prediction models (PLA, SA, LMS)
│   ├── proto/         # Node ↔ server protocol, message types, TCP/UDP servers
│   ├── metrics/       # Prometheus metric types and conversion
│   ├── pipcfg/        # pipconfig.json loading
│   └── utils/         # Data structures, storage, file / test output helpers
├── test/              # Test client and simulation run scripts
├── deploy/            # Raspberry Pi FL testbed scripts (Fig. 4)
├── fabric/            # FABRIC inference experiment notebook (Fig. 5)
├── Dockerfile         # Builds any component via the COMPONENT_PATH build arg
├── compose.yaml       # Full system: nodes + server proxy + Prometheus
├── composeBaseline.yaml
├── prometheusDocker.yml    # Prometheus config scraping via the server proxy
└── prometheusBaseline.yml  # Prometheus config scraping targets directly
```

## References

[1] R. Duvignau, M. Papatriantafilou, K. Peratinos, E. Nordström, P. Nyman. *Continuous Distributed Monitoring in the Evolved Packet Core*. Proc. of the 13th ACM International Conference on Distributed and Event-based Systems (DEBS), 2019, pp. 187–192.

## Acknowledgements

Originally based on [AlbinHal/prometheus-in-practice](https://github.com/AlbinHal/prometheus-in-practice).
