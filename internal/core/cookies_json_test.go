package core

import "testing"

func TestDecodeNativeCookies(t *testing.T) {
	got, err := decodeNativeCookies(`[{"name":"sid","value":"1","domain":"example.com","path":"/","expires":0,"secure":true,"httpOnly":false,"hostOnly":true,"sameSite":1}]`)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Name != "sid" || !got[0].Secure || !got[0].HostOnly {
		t.Fatalf("cookies = %#v", got)
	}
	empty, err := decodeNativeCookies("")
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty = %#v %v", empty, err)
	}
}
