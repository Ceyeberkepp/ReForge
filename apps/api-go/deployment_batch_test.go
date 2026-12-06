package main

import (
 "fmt"
 "testing"
)

func TestValidateBatchHosts(t *testing.T) {
 valid := make([]string, maxDeploymentBatch)
 for i := range valid { valid[i] = fmt.Sprintf("device-%d",i) }
 if err := validateBatchHosts(valid); err != nil { t.Fatal(err) }
 if err := validateBatchHosts(valid[:1]); err != nil { t.Fatal(err) }
 for _, ids := range [][]string{nil, {}, {"a","a"}, {""}, {" a"}, append(append([]string{},valid...), "extra")} {
  if err := validateBatchHosts(ids); err == nil { t.Errorf("accepted invalid batch %v",ids) }
 }
}
