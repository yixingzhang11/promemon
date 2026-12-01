#!/bin/bash

if [ "$#" -lt 2 ]; then
    echo "Usage: $0  <test duration (s)> <result folder name> <-b (rebuild project)>"
    exit 1
fi
duration=$1
cd ..
#NOW=$(date +"%d-%m-%T")
folder_name=$2
dirname="evaluation/results/$folder_name"
cat pipconfig.json
# clear stuff before running 
rm test/testoutput/producedoutput/* -f
rm test/testoutput/trueoutput/* -f
rm test/testoutput/latency/* -f


if [ "$3" = "-b" ]; then
  echo "STARTUP.SH: BUILDING"
  docker compose build
fi

echo "STARTUP.SH: LAUNCHING SYSTEM, RUNNING FOR ${duration} SECONDS"
sleep 1
docker compose up -d
echo "STARTUP.SH: CAPTURING TRAFFIC ON LOOPBACK"
docker run --rm --network host -v "$(pwd)/test:/out" alpine sh -c "apk add --no-cache tcpdump >/dev/null 2>&1 && timeout $duration tcpdump -i lo -w /out/sniffer_traffic.pcap; chmod 666 /out/sniffer_traffic.pcap"

echo "STARTUP.SH: EXITING SYSTEM,  RUNNING POST-TEST EVALUATIONS"
docker compose kill -s SIGINT
mkdir -p $dirname/graphs 
touch "$dirname/results.txt"
sleep 1
cp pipconfig.json $dirname/pipconfig.json
cp test/testoutput/sniffertargets $dirname/sniffertargets
cp test/baseline_traffic.pcap $dirname/baseline.pcap
cp test/sniffer_traffic.pcap $dirname/system.pcap
cp -R test/testoutput/producedoutput $dirname/producedoutput
cp -R test/testoutput/trueoutput $dirname/trueoutput
cp -R test/testoutput/latency $dirname/latency

python3 evaluation/mae.py $dirname/graphs >> $dirname/results.txt
python3 evaluation/mre.py >> $dirname/results.txt
python3 evaluation/commratio.py >> $dirname/results.txt
python3 evaluation/latency.py >> $dirname/results.txt


# clearing docker stuff
docker system prune --volumes -f > /dev/null 2>&1