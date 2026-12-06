package main

import "testing"

func TestDeploymentActionState(t *testing.T) {
	for _, tc := range []struct{ current, action, expected string; ok bool }{
		{"queued","cancel","canceled",true},
		{"waiting","cancel","canceled",true},
		{"waiting","retry","queued",true},
		{"failed","retry","queued",true},
		{"canceled","retry","queued",true},
		{"completed","retry","",false},
		{"completed","cancel","",false},
		{"running","cancel","",false},
		{"running","retry","",false},
		{"queued","retry","",false},
	} {
		status, _, progress, ok := deploymentActionState(tc.current, 42, tc.action)
		if status != tc.expected || ok != tc.ok || (ok && tc.action == "retry" && progress != 0) {
			t.Errorf("%s/%s got %q %d %v",tc.current,tc.action,status,progress,ok)
		}
	}
}

func TestWorkerHandoff(t *testing.T) {
	status, progress, step := "waiting", 0, "Waiting for imaging node"
	if !validWorkerHandoff(&status,&progress,&step) { t.Fatal("valid handoff rejected") }
	for _, invalid := range []string{"completed","running","failed","canceled","queued"} {
		if validWorkerHandoff(&invalid,&progress,&step) { t.Errorf("accepted status %s",invalid) }
	}
	for _, invalid := range []int{-1,1,100,101} {
		if validWorkerHandoff(&status,&invalid,&step) { t.Errorf("accepted progress %d",invalid) }
	}
	if validWorkerHandoff(nil,&progress,&step) || validWorkerHandoff(&status,nil,&step) || validWorkerHandoff(&status,&progress,nil) { t.Fatal("accepted incomplete handoff") }
}
