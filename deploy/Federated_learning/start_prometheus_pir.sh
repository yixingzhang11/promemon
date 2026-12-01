#!/bin/bash
cd "<PATH_TO_REPO>"

docker stop $(docker ps -q) 2>/dev/null
docker compose -f deploy/Federated_learning/composePi_FL_baseline_pir.yaml up -d
docker restart prometheus-pi-baseline-fl-pir

for ip in 192.168.50.12 192.168.50.13 192.168.50.14 192.168.50.15; do
  ssh pi@$ip "sudo date -s '$(date)'"
  ssh pi@$ip 'pkill -9 -u pi'
done

for ip in 192.168.50.12 192.168.50.13 192.168.50.14 192.168.50.15; do
  ssh pi@$ip 'cd <PI_WORKDIR> && nohup ./node_exporter --web.disable-exporter-metrics > node_exporter.log 2>&1 &' &
done

sleep 2

(
  sleep 10
  ssh pi@192.168.50.12 'source <PI_WORKDIR>/fl/bin/activate && python <PI_WORKDIR>/fl_client.py 0 4 192.168.50.10:4080' &
  ssh pi@192.168.50.13 'source <PI_WORKDIR>/fl/bin/activate && python <PI_WORKDIR>/fl_client.py 1 4 192.168.50.10:4080' &
  ssh pi@192.168.50.14 'source <PI_WORKDIR>/fl/bin/activate && python <PI_WORKDIR>/fl_client.py 2 4 192.168.50.10:4080' &
  ssh pi@192.168.50.15 'source <PI_WORKDIR>/fl/bin/activate && python <PI_WORKDIR>/fl_client.py 3 4 192.168.50.10:4080' &
  wait
) &

python3 ./deploy/Federated_learning/fl_server.py

sleep 10

for ip in 192.168.50.12 192.168.50.13 192.168.50.14 192.168.50.15; do
  ssh pi@$ip 'pkill -9 -f "node_exporter|node-pi|pi_monitor"'
done