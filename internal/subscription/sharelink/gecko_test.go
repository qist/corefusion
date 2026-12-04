package sharelink

import (
	"net/url"
	"strings"
	"testing"
)

// sing-box 入站归一后 gecko 在 hysteriaSettings 里，链接必须带独立的包长参数。
func TestGenerateHysteriaLinkGeckoFromHysteriaSettings(t *testing.T) {
	link := Generate(Node{
		Tag: "hy2", Protocol: "hysteria2", Host: "1.2.3.4", Port: 443,
		Settings: map[string]interface{}{"clients": []interface{}{map[string]interface{}{"auth": "PW"}}},
		StreamSettings: map[string]interface{}{
			"security": "tls",
			"hysteriaSettings": map[string]interface{}{
				"obfs": "gecko", "obfs_password": "OB",
				"obfs_min_packet_size": 600, "obfs_max_packet_size": 1000,
			},
		},
	})
	u, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if q.Get("obfs") != "gecko" || q.Get("obfs-password") != "OB" {
		t.Fatalf("obfs 参数不对: %s", link)
	}
	if q.Get("obfs-min-packet-size") != "600" || q.Get("obfs-max-packet-size") != "1000" {
		t.Fatalf("包长参数缺失: %s", link)
	}
}

// xray 入站的 gecko 在 finalmask.salamander.packetSize 里，链接必须是
// **obfs=gecko**（不是 salamander）+ 独立包长参数；写成 salamander 时
// mihomo 会按普通 salamander 握手，和开启了 gecko 的服务端对不上。
func TestGenerateHysteriaLinkGeckoFromFinalMask(t *testing.T) {
	link := Generate(Node{
		Tag: "hy2", Protocol: "hysteria2", Host: "1.2.3.4", Port: 443,
		Settings:       map[string]interface{}{"clients": []interface{}{map[string]interface{}{"auth": "PW"}}},
		StreamSettings: map[string]interface{}{"security": "tls"},
		FinalMask: map[string]interface{}{
			"udp": []interface{}{
				map[string]interface{}{
					"type":     "salamander",
					"settings": map[string]interface{}{"password": "OB", "packetSize": "512-1200"},
				},
			},
		},
	})
	u, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if q.Get("obfs") != "gecko" || q.Get("obfs-password") != "OB" {
		t.Fatalf("obfs 参数不对: %s", link)
	}
	if q.Get("obfs-min-packet-size") != "512" || q.Get("obfs-max-packet-size") != "1200" {
		t.Fatalf("包长参数缺失: %s", link)
	}
	if !strings.Contains(q.Get("fm"), `"packetSize":"512-1200"`) {
		t.Fatalf("fm 未保留 packetSize: %s", q.Get("fm"))
	}
}

// 历史随机值可能超过 1200；链接必须夹到安全上限，否则大包会被路径 MTU 丢弃，
// 表现为客户端拨号超时（mihomo 实测 662-2039 失败、512-1200 正常）。
func TestGenerateHysteriaLinkClampsOversizedPacketSize(t *testing.T) {
	link := Generate(Node{
		Tag: "hy2", Protocol: "hysteria2", Host: "1.2.3.4", Port: 443,
		Settings:       map[string]interface{}{"clients": []interface{}{map[string]interface{}{"auth": "PW"}}},
		StreamSettings: map[string]interface{}{"security": "tls"},
		FinalMask: map[string]interface{}{
			"udp": []interface{}{
				map[string]interface{}{
					"type":     "salamander",
					"settings": map[string]interface{}{"password": "OB", "packetSize": "662-2039"},
				},
			},
		},
	})
	u, _ := url.Parse(link)
	q := u.Query()
	if q.Get("obfs") != "gecko" || q.Get("obfs-min-packet-size") != "662" || q.Get("obfs-max-packet-size") != "1200" {
		t.Fatalf("超限包长未夹紧: %s", link)
	}
	if strings.Contains(q.Get("fm"), "2039") {
		t.Fatalf("fm 仍带超限值: %s", q.Get("fm"))
	}
}
