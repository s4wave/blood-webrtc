package main

import (
	"encoding/hex"
	"fmt"

	"github.com/pion/srtp/v3"
)

// profiles lists the profiles that WebRTC negotiates by their number in the use_srtp extension.
var profiles = []srtp.ProtectionProfile{
	srtp.ProtectionProfileAes128CmHmacSha1_80,
	srtp.ProtectionProfileAes128CmHmacSha1_32,
	srtp.ProtectionProfileAeadAes128Gcm,
	srtp.ProtectionProfileAeadAes256Gcm,
}

// rtpPacket returns a packet with one contributing source, an extension and a payload.
func rtpPacket(sequence uint16) []byte {
	packet := []byte{0x91, 0xe0, byte(sequence >> 8), byte(sequence), 0, 0, 0, 9, 0xca, 0xfe, 0xba, 0xbe, 0, 0, 0, 7, 0xbe, 0xde, 0, 1, 0x10, 0xaa, 0, 0}
	return append(packet, []byte("payload")...)
}

// rtcpPacket returns an empty receiver report followed by a picture loss indication.
func rtcpPacket() []byte {
	return []byte{0x80, 201, 0, 1, 0xca, 0xfe, 0xba, 0xbe, 0x81, 206, 0, 2, 0xca, 0xfe, 0xba, 0xbe, 1, 2, 3, 4}
}

// printVectors writes what Pion makes of one stream that wraps and of two RTCP compounds, for each profile.
func printVectors() error {
	for _, profile := range profiles {
		keySize, err := profile.KeyLen()
		if err != nil {
			return err
		}
		saltSize, err := profile.SaltLen()
		if err != nil {
			return err
		}
		key, salt := make([]byte, keySize), make([]byte, saltSize)
		for i := range key {
			key[i] = byte(i + 1)
		}
		for i := range salt {
			salt[i] = byte(i + 0x80)
		}
		context, err := srtp.CreateContext(key, salt, profile)
		if err != nil {
			return err
		}
		for _, sequence := range []uint16{65535, 0} {
			sealed, err := context.EncryptRTP(nil, rtpPacket(sequence), nil)
			if err != nil {
				return err
			}
			fmt.Println(uint16(profile), "rtp", hex.EncodeToString(sealed))
		}
		context.SetIndex(0xcafebabe, 0)
		for range 2 {
			sealed, err := context.EncryptRTCP(nil, rtcpPacket(), nil)
			if err != nil {
				return err
			}
			fmt.Println(uint16(profile), "rtcp", hex.EncodeToString(sealed))
		}
	}
	return nil
}
