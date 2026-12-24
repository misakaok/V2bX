package node

import (
	"testing"

	"github.com/InazumaV/V2bX/api/panel"
)

func TestCompareUserList_DetectsDeviceLimitChange(t *testing.T) {
	oldUsers := []panel.UserInfo{
		{Id: 1, Uuid: "u1", SpeedLimit: 10, DeviceLimit: 2},
		{Id: 2, Uuid: "u2", SpeedLimit: 0, DeviceLimit: 1},
	}
	newUsers := []panel.UserInfo{
		{Id: 1, Uuid: "u1", SpeedLimit: 10, DeviceLimit: 5}, // DeviceLimit changed!
		{Id: 2, Uuid: "u2", SpeedLimit: 0, DeviceLimit: 1},  // unchanged
	}
	deleted, added := compareUserList(oldUsers, newUsers)
	if len(deleted) != 1 || deleted[0].Uuid != "u1" || deleted[0].DeviceLimit != 2 {
		t.Fatalf("expected u1 (old DeviceLimit=2) in deleted, got %+v", deleted)
	}
	if len(added) != 1 || added[0].Uuid != "u1" || added[0].DeviceLimit != 5 {
		t.Fatalf("expected u1 (new DeviceLimit=5) in added, got %+v", added)
	}
}
