#!/bin/bash

if [ "$#" -lt 1 ]; then
    echo "Usage: $0  <test duration (s)> <-b (rebuild project)>"
    exit 1
fi
duration=$1
cd ..
if [ "$2" = "-b" ]; then
  echo "STARTUP.SH: BUILDING"
  docker compose build
fi

cat pipconfig.json

echo STARTUP.SH RUNNING PROMETHEUS BASELINE FOR ${duration} SECONDS
sleep 1
docker compose -f composeBaseline.yaml up -d
echo STARTUP.SH: CAPTURING TRAFFIC ON LOOPBACK
touch test/baseline_traffic.pcap
docker run --rm --network host -v "$(pwd)/test:/out" alpine sh -c "apk add --no-cache tcpdump >/dev/null 2>&1 && timeout $duration tcpdump -i lo -w /out/baseline_traffic.pcap; chmod 666 /out/baseline_traffic.pcap"
docker compose kill -s SIGINT
echo STARTUP.SH: BASELINE DONE
sleep 1

#echo STARTUP.SH: LAUNCHING SYSTEM, RUNNING FOR ${duration} SECONDS
#sleep 1
#docker compose up -d
#echo "STARTUP.SH: CAPTURING TRAFFIC ON LOOPBACK"
## need 2 fix this part !!
#touch test/sniffer_traffic.pcap
#tshark -i lo -a duration:"$duration" -w test/sniffer_traffic.pcap --only-protocols tcp,udp,http
#chmod 666 test/sniffer_traffic.pcap
#
## MEASURE THINGS HERE (?)
##sleep "$duration"
## Shutdown system gracefully
#echo "STARTUP.SH: EXITING SYSTEM,  RUNNING POST-TEST EVALUATIONS"
#docker compose kill -s SIGINT
#sleep 1
#python3 evaluation/mae.py
#python3 evaluation/commratio.py
## CREATE GRAPHS HERE (?)
