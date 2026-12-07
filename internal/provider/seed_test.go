package provider

import (
	"context"
	"testing"
)

// A caller that has to be able to repeat a sampled answer — a judge scoring at
// temperature 0 with a fixed seed — asks for the seed on the context, and it
// reaches the body; a call that asked for none carries none.
func TestASeedAskedForReachesTheBodyAndNoneIsSentOtherwise(t *testing.T) {
	client, recorded := newTestClient(t, Config{})
	if _, err := client.CompleteWithMessages(WithSeed(context.Background(), 7), userMessages("judge this")); err != nil {
		t.Fatal(err)
	}
	if _, err := client.CompleteWithMessages(context.Background(), userMessages("hello")); err != nil {
		t.Fatal(err)
	}
	if got, _ := recorded.body(0)["seed"].(float64); got != 7 {
		t.Fatalf("request body = %#v, want seed 7", recorded.body(0))
	}
	if _, present := recorded.body(1)["seed"]; present {
		t.Fatalf("request body = %#v, want no seed", recorded.body(1))
	}
}
