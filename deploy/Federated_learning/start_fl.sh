#!/bin/bash

for ip in 192.168.50.12 192.168.50.13 192.168.50.14 192.168.50.15; do
  ssh pi@$ip 'pkill -9 -u pi'
done

(
  sleep 10
  ssh pi@192.168.50.12 'source <PI_WORKDIR>/fl/bin/activate && python <PI_WORKDIR>/fl_client.py 0 4 192.168.50.10:4080' &
  ssh pi@192.168.50.13 'source <PI_WORKDIR>/fl/bin/activate && python <PI_WORKDIR>/fl_client.py 1 4 192.168.50.10:4080' &
  ssh pi@192.168.50.14 'source <PI_WORKDIR>/fl/bin/activate && python <PI_WORKDIR>/fl_client.py 2 4 192.168.50.10:4080' &
  ssh pi@192.168.50.15 'source <PI_WORKDIR>/fl/bin/activate && python <PI_WORKDIR>/fl_client.py 3 4 192.168.50.10:4080' &
  wait
) &

python3 fl_server.py

sleep 10