package main

import (
	"fmt"
	"net"

	"github.com/pion/interceptor"
	"github.com/pion/turn/v5"
)

// newRegistry returns an empty chain of interceptors.
func newRegistry() *interceptor.Registry { return &interceptor.Registry{} }

// serveTurn runs a TURN server on the loopback with the account of the test and reports its port.
func serveTurn() (func(), error) {
	socket, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	key := turn.GenerateAuthKey("user", "blood", "secret")
	server, err := turn.NewServer(turn.ServerConfig{
		Realm: "blood",
		AuthHandler: func(attributes *turn.RequestAttributes) (string, []byte, bool) {
			return attributes.Username, key, attributes.Username == "user"
		},
		PacketConnConfigs: []turn.PacketConnConfig{{
			PacketConn:            socket,
			RelayAddressGenerator: &turn.RelayAddressGeneratorStatic{RelayAddress: net.IPv4(127, 0, 0, 1), Address: "127.0.0.1"},
		}},
	})
	if err != nil {
		return nil, err
	}
	fmt.Printf("turn %d\n", socket.LocalAddr().(*net.UDPAddr).Port)
	return func() { _ = server.Close() }, nil
}
