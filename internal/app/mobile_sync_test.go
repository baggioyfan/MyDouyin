package app

import "testing"

// 云同步只在本地导出的内容与云端不同时才 PUT：每轮 15 分钟的自动同步
// 若内容没变，之前也会把整个同步文件重传一遍，白白消耗网盘上传流量。
func TestSyncNeedsPutOnlyWhenContentDiffers(t *testing.T) {
	payload := []byte("gzip-bytes")
	if !syncNeedsPut(nil, payload) {
		t.Fatal("missing remote file must be uploaded")
	}
	if syncNeedsPut(payload, payload) {
		t.Fatal("identical remote and local must skip the upload")
	}
	if !syncNeedsPut(payload, []byte("newer")) {
		t.Fatal("changed local payload must be uploaded")
	}
	if !syncNeedsPut([]byte("older"), []byte("newer")) {
		t.Fatal("different remote and local must be uploaded")
	}
}
