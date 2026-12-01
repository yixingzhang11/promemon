import time
import csv
import os

os.makedirs("output/pi_status", exist_ok=True)
f = open(f"output/pi_status/{time.strftime('%Y%m%d_%H%M')}.csv", "a")
writer = csv.writer(f)

with open("/proc/stat") as s:
    prev = [int(x) for x in s.readline().split()[1:]]
with open("/proc/net/dev") as n:
    for line in n.readlines()[2:]:
        if "wlan0" in line:
            p = line.split()
            prev_rx, prev_tx = int(p[1]), int(p[9])

while True:
    time.sleep(1)

    with open("/proc/stat") as s:
        cur = [int(x) for x in s.readline().split()[1:]]
    cpu = 100 * (1 - (cur[3]-prev[3]) / (sum(cur)-sum(prev)))
    prev = cur

    with open("/proc/net/dev") as n:
        for line in n.readlines()[2:]:
            if "wlan0" in line:
                p = line.split()
                rx, tx = int(p[1]), int(p[9])
    mbps_rx = (rx-prev_rx) * 8 / 1e6
    mbps_tx = (tx-prev_tx) * 8 / 1e6

    prev_rx, prev_tx = rx, tx

    writer.writerow([time.time(), cpu, mbps_rx, mbps_tx])
    f.flush()
