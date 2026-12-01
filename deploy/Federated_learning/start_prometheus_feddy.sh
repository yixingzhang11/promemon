#!/bin/bash
cd "<PATH_TO_REPO>"
RUN=$(date +%Y%m%d_%H%M%S)


pkill -9 server-mac
PIP_CONFIG_PATH=pipconfig.json SERVER_TCPUDP_ADDR=192.168.50.10:7777 SERVER_HTTP_ADDR=127.0.0.1:8081 \
  nohup ./server-mac -native > server-mac.log 2>&1 &
SERVER_PID=$!

docker stop $(docker ps -q) 2>/dev/null
docker compose -f deploy/Federated_learning/composePi_FL.yaml up -d
docker restart prometheus-pi-fl

for ip in 192.168.50.12 192.168.50.13 192.168.50.14 192.168.50.15; do
  ssh pi@$ip 'sudo systemctl restart systemd-timesyncd'
  ssh pi@$ip 'pkill -9 -f "node_exporter|node-pi"'
done

sleep 5

# # start the pi_monitor.py script on each Raspberry Pi device in the background
# for ip in 192.168.50.12 192.168.50.13 192.168.50.14 192.168.50.15; do
#   ssh pi@$ip 'cd <PI_WORKDIR> && python3 pi_monitor.py &' &
# done

# sleep 10

# tcpdump -i en11 -w "<PATH_TO_REPO>/evaluation/paper_plots/pcap/ours_$RUN.pcap" 'tcp port 7777' > /dev/null 2>&1 &
# TCPDUMP_PID=$!


# start the node_pi proxy and node_exporter on each Raspberry Pi device
for ip in 192.168.50.12 192.168.50.13 192.168.50.14 192.168.50.15; do
  ssh pi@$ip 'cd <PI_WORKDIR> && chmod +x pi-start.sh node-pi node_exporter && ./pi-start.sh'
done

sleep 2

# fire the 4 FL clients in the background after a short delay, so they only
# start connecting once fl_server.py below has had time to bind and listen
(
  sleep 10
  ssh pi@192.168.50.12 'source <PI_WORKDIR>/fl/bin/activate && python <PI_WORKDIR>/fl_client.py 0 4 192.168.50.10:4080' &
  ssh pi@192.168.50.13 'source <PI_WORKDIR>/fl/bin/activate && python <PI_WORKDIR>/fl_client.py 1 4 192.168.50.10:4080' &
  ssh pi@192.168.50.14 'source <PI_WORKDIR>/fl/bin/activate && python <PI_WORKDIR>/fl_client.py 2 4 192.168.50.10:4080' &
  ssh pi@192.168.50.15 'source <PI_WORKDIR>/fl/bin/activate && python <PI_WORKDIR>/fl_client.py 3 4 192.168.50.10:4080' &
  wait
) &

# run the server in the foreground: shows live output, and blocks here until
# training finishes (num_rounds completed), so cleanup below only runs after
python3 ./deploy/Federated_learning/fl_server.py

# quite the server to write communication ratio in
kill -INT $SERVER_PID
wait $SERVER_PID
# quite the tcpdump process to write the pcap file in
# kill -INT $TCPDUMP_PID


sleep 10

# experiment finished, kill all processes on every Raspberry Pi device
for ip in 192.168.50.12 192.168.50.13 192.168.50.14 192.168.50.15; do
  ssh pi@$ip 'pkill -9 -f "node_exporter|node-pi|pi_monitor"'
done

# transfer the results from the Raspberry Pi devices to the local machine
# for ip in 192.168.50.12 192.168.50.13 192.168.50.14 192.168.50.15; do
#     rsync -avz pi@$ip:<PI_WORKDIR>/output/trueoutput/ evaluation/paper_plots/pi_results/$ip/
#     rsync -avz pi@$ip:<PI_WORKDIR>/output/latency/ evaluation/paper_plots/pi_results/$ip/
#     # scp pi@$ip:<PI_WORKDIR>/capture.pcap evaluation/paper_plots/pi_results/$ip/capture.pcap
# done

# for ip in 192.168.50.12 192.168.50.13 192.168.50.14 192.168.50.15; do
#     mkdir -p evaluation/paper_plots/pi_results/$RUN/$ip
#     scp pi@$ip:<PI_WORKDIR>/output/trueoutput/$ip evaluation/paper_plots/pi_results/$RUN/$ip/trueoutput
#     scp pi@$ip:<PI_WORKDIR>/output/latency/$ip    evaluation/paper_plots/pi_results/$RUN/$ip/latency_node
#     cp output/producedoutput/$ip              evaluation/paper_plots/pi_results/$RUN/$ip/producedoutput
#     cp output/latency/$ip                     evaluation/paper_plots/pi_results/$RUN/$ip/latency_server
# done
