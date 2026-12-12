package agent

import (
	"testing"

	"corefusion/internal/model/entity"
)

// 负速率来自累计计数器回退（核心重启 / trafficsync 每 30s reset）。
// 读接口必须裁剪，否则 Dashboard「用户流量」求和后会显示 -11001 B/s。
func TestClampMetricRates(t *testing.T) {
	m := &entity.ServerMetric{
		NetRxBytes:        -1,
		NetTxBytes:        -2,
		DiskReadBytesSec:  -3,
		DiskWriteBytesSec: -4,
		TrafficUplink:     -11001,
		TrafficDownlink:   -20000,
	}
	clampMetricRates(m)
	if m.NetRxBytes != 0 || m.NetTxBytes != 0 ||
		m.DiskReadBytesSec != 0 || m.DiskWriteBytesSec != 0 ||
		m.TrafficUplink != 0 || m.TrafficDownlink != 0 {
		t.Fatalf("negative rates should be clamped to 0: %+v", m)
	}

	ok := &entity.ServerMetric{
		NetRxBytes:      306,
		NetTxBytes:      512,
		TrafficUplink:   1234,
		TrafficDownlink: 5678,
	}
	clampMetricRates(ok)
	if ok.NetRxBytes != 306 || ok.NetTxBytes != 512 ||
		ok.TrafficUplink != 1234 || ok.TrafficDownlink != 5678 {
		t.Fatalf("positive rates must be kept: %+v", ok)
	}

	clampMetricRates(nil) // 不应 panic
}

func TestNonNegativeRate(t *testing.T) {
	for in, want := range map[int64]int64{-1: 0, 0: 0, 1: 1, 1 << 40: 1 << 40} {
		if got := nonNegativeRate(in); got != want {
			t.Errorf("nonNegativeRate(%d) = %d, want %d", in, got, want)
		}
	}
}
