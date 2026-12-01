package proto

import (
	"bytes"
	"fmt"
	"log"
	"net"
	"time"

	"github.com/shamaton/msgpack/v2"
)

// UDPServer implements proto.Protocol .
type UDPServer struct {
	handler  func([]byte, Addr)
	shutdown chan struct{}
	bindAddr Addr
}

// NewUDPServer returns a new UDP server with the given handler.
func NewUDPServer(addr Addr, handler func([]byte, Addr)) (*UDPServer, error) {
	return &UDPServer{
		handler:  handler,
		shutdown: make(chan struct{}),
		bindAddr: addr,
	}, nil
}

// StartServer is the entrypoint to the UDP server.
func (s *UDPServer) StartServer() {
	go s.Run()
}

// Run starts the UDP listener and dispatches received messages to the handler.
func (s *UDPServer) Run() {
	addr, err := net.ResolveUDPAddr("udp", s.bindAddr.String())
	if err != nil {
		log.Printf("Error resolving UDP address: %v\n", err)
	}

	conn, err := net.ListenUDP("udp", addr)
	if err != nil {
		log.Printf("Error listening on UDP: %v\n", err)
	}
	log.Printf("UDP Listening on %s:%d\n", addr.IP.String(), addr.Port)
	defer conn.Close()

	buffer := make([]byte, MaxUDPPayload)

	for {
		select {
		case <-s.shutdown:
			log.Printf("UDP server shutdown")

			return
		default:
			n, clientUDPAddr, err := conn.ReadFromUDP(buffer)
			if err != nil {
				log.Printf("Error reading UDP message %v\n", err)
			}
			clientAddr := FromUDPAddr(clientUDPAddr)
			temp := make([]byte, n)
			copy(temp, buffer[:n])
			go s.handler(temp, clientAddr)
		}
	}
}

// StopServer gracefully shuts down the server.
func (s *UDPServer) StopServer() {
	close(s.shutdown)
}

// Send sends a *Message to ip. Handles marshalling and encoding.
func (s *UDPServer) Send(ip Addr, msg any, msgType MsgType) error {
	data, err := msgpack.Marshal(msg)
	if err != nil {
		return fmt.Errorf("UDPServer.Send() marshal: %w", err)
	}
	//log.Printf("Sending UDP to %s\n", ip.String())
	//addr, err := net.ResolveUDPAddr("udp", ip.String())
	//if err != nil {
	//	return fmt.Errorf("udpserver resolve udp addr: %w", err)
	//}
	udpMsg := &ProtoMessage{
		Length:  uint32(len(data)),
		MsgType: uint32(msgType),
		Payload: data,
	}
	var b bytes.Buffer
	if err := Encode(&b, udpMsg); err != nil {
		return fmt.Errorf("failed to encode protomessage: %w", err)
	}
	localAddr, err := net.ResolveUDPAddr("udp", s.bindAddr.Host()+":0")
	if err != nil {
		log.Fatalf("Failed to resolve local address: %s", err)
	}
	dialer := &net.Dialer{
		LocalAddr: localAddr,
		Timeout:   5 * time.Second,
	}
	conn, err := dialer.Dial("udp", ip.String())
	if err != nil {
		return fmt.Errorf("failed to dial udp: %w", err)
	}
	defer conn.Close()
	if _, err := conn.Write(b.Bytes()); err != nil {
		return fmt.Errorf("failed to write to udp conn %w", err)
	}
	return nil
}

func (s *UDPServer) Dial(ip Addr) (*net.Conn, error) {
	return nil, nil
}
func (s *UDPServer) SendWithConn(conn *net.Conn, ip Addr, msg any, msgType MsgType) error {
	return s.Send(ip, msg, msgType)
}
