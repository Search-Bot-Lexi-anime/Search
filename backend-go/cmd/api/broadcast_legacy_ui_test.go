package main
import("testing")
func TestOriginal9242119BroadcastSummaryFormatting(t *testing.T){
 a:=broadcastJob{Delivered:12,Failed:1}
 if got:=legacyBroadcastResult(a);got!="✨ Broadcast complete. Delivered: 12. Failed: 1."{t.Fatal(got)}
 a.Pin=true;a.Pinned=11;a.PinFailed=1
 if got:=legacyBroadcastResult(a);got!="✨ Pin broadcast complete. Delivered: 12. Delivery failed: 1. Pinned: 11. Pin failed: 1."{t.Fatal(got)}
}
