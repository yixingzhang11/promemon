#!/bin/bash
cd "$(dirname "$0")"
pkill -9 node_exporter
pkill -9 node-pi
nohup ./node_exporter --web.disable-exporter-metrics > node_exporter.log 2>&1 &
nohup ./node-pi -node 192.168.50.15:7777 -proxyserver 192.168.50.10:7777 -target 127.0.0.1:9100 -interval 1 -epsilon-percentage 0.15 -priority-config priority.json -model sa > node-pi.log 2>&1 &
