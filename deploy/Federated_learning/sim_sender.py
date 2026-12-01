import socket, time

s = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
s.connect(("192.168.50.10", 5555))
data = b"0" * 70000
while True:
    s.sendall(data)
    time.sleep(1)
