#!/bin/bash
cd "$(dirname "$0")"


for i in 1 2 3 4 5 6 7 8 9 10; do
  ./start_fl.sh 2>&1 | tee /dev/tty | grep "Run finished" | sed "s/^/$(date +%F_%T) /" >> fl_results/1mbps/no_collection/set_pir/results_fl_MLP_0,1M.log
  ./start_prometheus.sh 2>&1 | tee /dev/tty | grep "Run finished" | sed "s/^/$(date +%F_%T) /" >> fl_results/1mbps/no_collection/set_pir/results_prometheus_MLP_0,1M.log
  ./start_prometheus_pir.sh 2>&1 | tee /dev/tty | grep "Run finished" | sed "s/^/$(date +%F_%T) /" >> fl_results/1mbps/no_collection/set_pir/results_prometheus_pir_MLP_0,1M.log
  ./start_prometheus_feddy.sh 2>&1 | tee /dev/tty | grep "Run finished" | sed "s/^/$(date +%F_%T) /" >> fl_results/1mbps/no_collection/set_pir/results_prometheus_feddy_MLP_0,1M.log
done
