package proto

import (
	"log"
	"net"
	"strconv"
)

// HOST:PORT
type Addr string

// "localhost:8080"
func ToAddr(s string) (a Addr) {
	a, _ = Addr(s).convertLocalHost()
	return
}

func (addr Addr) convertLocalHost() (newAddr Addr, ok bool) {
	switch addr.Host() {
	case "127.0.0.1":
		fallthrough
	case "localhost":
		fallthrough
	case "::1":
		return Addr("127.0.0.1:" + addr.Port()), true
	default:
		return addr, false
	}
}

func (addr Addr) TranslateToProxyPort() string {
	// Add more refined translation later
	return addr.Host() + ":7777"
}

func (addr Addr) Host() string {
	host, _, err := net.SplitHostPort(string(addr))
	if err != nil {
		log.Fatalf("Error on extracting port: %w\n", err)
	}
	return host
}

func (addr Addr) Port() string {
	_, port, err := net.SplitHostPort(string(addr))
	if err != nil {
		log.Fatalf("Error on extracting port: %w\n", err)
	}
	return port
}

func (addr Addr) String() string {
	return string(addr)
}

func (addr Addr) ToUDPAddr() *net.UDPAddr {
	port, _ := strconv.Atoi(addr.Port())
	ua := &net.UDPAddr{
		IP:   net.IP(addr.Host()),
		Port: port,
	}
	return ua
}

func FromUDPAddr(udpaddr *net.UDPAddr) Addr {
	a := ToAddr(udpaddr.String())
	return a
}
