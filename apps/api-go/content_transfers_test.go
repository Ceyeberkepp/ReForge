package main

import (
 "testing"
 "time"
)

func TestTransferLocksIndependent(t *testing.T) {
 first:=transferMutex("00000000-0000-4000-8000-000000000001")
 if first!=transferMutex("00000000-0000-4000-8000-000000000001"){t.Fatal("same transfer must share lock")}
 first.Lock()
 defer first.Unlock()
 second:=transferMutex("00000000-0000-4000-8000-000000000002")
 done:=make(chan struct{})
 go func(){second.Lock();second.Unlock();close(done)}()
 select{case <-done:case <-time.After(time.Second):t.Fatal("independent transfer blocked")}
}
