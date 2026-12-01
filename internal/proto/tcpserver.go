package proto

import (
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/shamaton/msgpack/v2"
)

// Implements proto.Protocol
type TCPServer struct {
	localAddr  string
	wg         sync.WaitGroup
	listener   net.Listener
	connection chan net.Conn
	shutdown   chan struct{}
	handler    func(net.Conn)
}

func NewTCPServer(bindAddr Addr, handler func(net.Conn)) (*TCPServer, error) {
	listener, err := net.Listen("tcp", bindAddr.String())
	if err != nil {
		return nil, fmt.Errorf("failed to create listener: %w", err)
	}
	return &TCPServer{
		localAddr:  bindAddr.Host(),
		listener:   listener,
		connection: make(chan net.Conn),
		shutdown:   make(chan struct{}),
		handler:    handler,
	}, nil
}

func (s *TCPServer) acceptConnections() {
	defer s.wg.Done()
	for {
		select {
		case <-s.shutdown:
			return
		default:
			conn, err := s.listener.Accept()
			if err != nil {
				fmt.Printf("accept: %s", err)
				continue
			}
			s.connection <- conn
		}
	}
}

func (s *TCPServer) handleConnections() {
	defer s.wg.Done()
	for {
		select {
		case <-s.shutdown:
			return
		case conn := <-s.connection:
			go s.handler(conn)
		}
	}
}

func (s *TCPServer) StartServer() {
	s.wg.Add(2)
	go s.acceptConnections()
	go s.handleConnections()
}

func (s *TCPServer) StopServer() {
	close(s.shutdown)
	s.listener.Close()

	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		return
	case <-time.After(time.Second):
		fmt.Println("Timed out waiting for connections to finish.")
		return
	}
}

// starts up a new connection
func (s *TCPServer) Dial(ip Addr) (*net.Conn, error) {
	localAddr, err := net.ResolveTCPAddr("tcp", s.localAddr+":0")
	if err != nil {
		return nil, fmt.Errorf("resolve local addr %s: %w\n", s.localAddr, err)
	}
	dialer := &net.Dialer{
		LocalAddr: localAddr,
		KeepAlive: 60 * time.Second,
	}

	conn, err := dialer.Dial("tcp", ip.String())
	if err != nil {
		return nil, fmt.Errorf("failed on dial: %w", err)
	}
	return &conn, nil
}

// sends with given conn, if conn is nil, calls on send to start a new connection
func (s *TCPServer) SendWithConn(conn *net.Conn, ip Addr, msg any, msgType MsgType) error {
	if conn == nil {
		var err error
		conn, err = s.Dial(ip)
		if err != nil {
			return fmt.Errorf("failed on dial: %w\n", err)
		}
	}
	data, err := msgpack.Marshal(msg)
	if err != nil {
		return fmt.Errorf("TCPServer.Send() marshal: %w", err)
	}
	tcpMsg := &ProtoMessage{
		Length:  uint32(len(data)),
		MsgType: uint32(msgType),
		Payload: data,
	}
	if err := Encode(*conn, tcpMsg); err != nil {
		return fmt.Errorf("Failed to write to conn: %w", err)
	}
	return nil

}

// msg must be a pointer to a Message
func (s *TCPServer) Send(ip Addr, msg any, msgType MsgType) error {
	//Used for sending messages between proxies
	conn, err := s.Dial(ip)
	if err != nil {
		return fmt.Errorf("knas i send: %w", err)
	}
	err = s.SendWithConn(conn, ip, msg, msgType)
	if err != nil {
		return fmt.Errorf("knas i sendwithconn: %w", err)
	}
	err = (*conn).Close()
	if err != nil {
		return err
	}
	return nil
}
