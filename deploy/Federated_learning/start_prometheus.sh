#!/bin/bash
cd "<PATH_TO_REPO>"

docker stop $(docker ps -q) 2>/dev/null
docker compose -f deploy/Federated_learning/composePi_FL_baseline.yaml up -d
docker restart prometheus-pi-baseline-fl

for ip in 192.168.50.12 192.168.50.13 192.168.50.14 192.168.50.15; do
  ssh pi@$ip 'sudo systemctl restart systemd-timesyncd'
  ssh pi@$ip 'pkill -9 -u pi'
done

tcpdump -i en11 -w "<PATH_TO_REPO>/evaluation/paper_plots/pcap/vanillaP_$(date +%Y%m%d_%H%M%S).pcap" 'tcp port 9100' > /dev/null 2>&1 &
TCPDUMP_PID=$!

# record current time to calcualte the scraped sample in the prometheus later
START=$(date +%s)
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

kill -INT $TCPDUMP_PID

curl -s 'http://localhost:9090/api/v1/query_range' \
  --data-urlencode 'query=scrape_samples_scraped' \
  --data-urlencode "start=$START" \
  --data-urlencode "end=$(date +%s)" \
  --data-urlencode 'step=1' > "evaluation/paper_plots/pcap/vanillaP_samples_$(date +%Y%m%d_%H%M%S).json"

sleep 5

for ip in 192.168.50.12 192.168.50.13 192.168.50.14 192.168.50.15; do
  ssh pi@$ip 'pkill -9 -f "node_exporter|node-pi|pi_monitor"'
done