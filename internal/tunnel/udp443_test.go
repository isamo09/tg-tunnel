package tunnel

import (
	"bytes"
	"encoding/binary"
	"net/netip"
	"testing"
)

func TestRejectUDP443IPv4(t *testing.T) {
	p := make([]byte, 36)
	p[0], p[8], p[9] = 0x45, 64, 17
	binary.BigEndian.PutUint16(p[2:4], uint16(len(p)))
	copy(p[12:16], []byte{10,231,0,2})
	copy(p[16:20], []byte{192,0,2,10})
	binary.BigEndian.PutUint16(p[20:22], 12345)
	binary.BigEndian.PutUint16(p[22:24], 443)
	binary.BigEndian.PutUint16(p[24:26], 16)
	r := rejectUDP443(p)
	if len(r) != 28+len(p) || r[20] != 3 || r[21] != 3 || !bytes.Equal(r[12:16], p[16:20]) || !bytes.Equal(r[16:20],p[12:16]) || !bytes.Equal(r[28:],p) {
		t.Fatalf("bad IPv4 rejection: %x",r)
	}
	if internetChecksum(r[:20]) != 0 || internetChecksum(r[20:]) != 0 { t.Fatal("bad checksum") }
	binary.BigEndian.PutUint16(p[22:24],53)
	if rejectUDP443(p) != nil { t.Fatal("DNS must pass") }
	binary.BigEndian.PutUint16(p[22:24],443)
	copy(p[16:20], []byte{192,168,1,1})
	if rejectUDP443(p) != nil { t.Fatal("LAN must pass") }
	copy(p[16:20], []byte{192,0,2,10})
	p[6] = 0x20
	if rejectUDP443(p) != nil { t.Fatal("fragment must pass") }
}
func TestRejectUDP443IPv6(t *testing.T) {
	p := make([]byte, 60)
	p[0],p[6],p[7] = 0x60,17,64
	binary.BigEndian.PutUint16(p[4:6],20)
	src := netip.MustParseAddr("fd82:7467:7475::2").As16()
	dst := netip.MustParseAddr("2001:db8::10").As16()
	copy(p[8:24],src[:]); copy(p[24:40],dst[:])
	binary.BigEndian.PutUint16(p[40:42],12345)
	binary.BigEndian.PutUint16(p[42:44],443)
	binary.BigEndian.PutUint16(p[44:46],20)
	r := rejectUDP443(p)
	if len(r)!=48+len(p) || r[40]!=1 || r[41]!=4 || !bytes.Equal(r[8:24],dst[:]) || !bytes.Equal(r[24:40],src[:]) || !bytes.Equal(r[48:],p) { t.Fatalf("bad IPv6 rejection %x",r) }
	pseudo := make([]byte,len(r))
	copy(pseudo[:32],r[8:40])
	binary.BigEndian.PutUint32(pseudo[32:36],uint32(len(r)-40))
	pseudo[39]=58
	copy(pseudo[40:],r[40:])
	if internetChecksum(pseudo)!=0 { t.Fatal("bad IPv6 checksum") }
	p[6]=44
	if rejectUDP443(p)!=nil { t.Fatal("extension header must pass") }
}
func TestRejectUDP443Truncated(t *testing.T) {
	for n:=0;n<50;n++ { p:=make([]byte,n); if n>0 { p[0]=0x4f }; if rejectUDP443(p)!=nil { t.Fatal("truncated packet rejected") } }
}
