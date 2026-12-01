package proto

import (
	"encoding/binary"
	"fmt"
	"io"
	"net"
)

/*

 */

const MaxUDPPayload = 65507

type Protocol interface {
	StartServer()
	StopServer()
	Send(Addr, any, MsgType) error
	SendWithConn(conn *net.Conn, ip Addr, msg any, msgType MsgType) error
	Dial(ip Addr) (*net.Conn, error)
}

const (
	Length         = 4
	HeaderSize     = 8
	MaxPayloadSize = 1 << 20 // 1MB limit
)

/*
Protocol Header (as of now)
HEADER:

	4 BYTE Length (of payload)
	4 BYTE MsgType
	PAYLOAD 1MB (json-marshalled Message type)
*/
type ProtoMessage struct {
	Length  uint32
	MsgType uint32
	Payload []byte
}

func Encode(w io.Writer, msg *ProtoMessage) error {
	header := make([]byte, HeaderSize+len(msg.Payload))
	binary.BigEndian.PutUint32(header[0:4], msg.Length)
	binary.BigEndian.PutUint32(header[4:8], msg.MsgType)
	_, err := binary.Encode(header[8:], binary.BigEndian, msg.Payload)
	if err != nil {
		return fmt.Errorf("encode message failed: %v", err)
	}
	if _, err := w.Write(header); err != nil {
		return fmt.Errorf("encode, payload write: %w", err)
	}
	return nil
}

func Decode(w io.Reader) (*ProtoMessage, error) {
	header := make([]byte, HeaderSize)
	if _, err := io.ReadFull(w, header); err != nil {
		return nil, fmt.Errorf("decode :%w", err)
	}

	payloadLen := binary.BigEndian.Uint32(header[0:4])
	msgType := binary.BigEndian.Uint32(header[4:8])

	if payloadLen > MaxPayloadSize {
		return nil, fmt.Errorf("decode: payloadlength exceeds limit")
	}
	payload := make([]byte, payloadLen)
	if _, err := io.ReadFull(w, payload); err != nil {
		return nil, fmt.Errorf("decode: %w", err)
	}

	return &ProtoMessage{
		Length:  payloadLen,
		MsgType: msgType,
		Payload: payload,
	}, nil
}
