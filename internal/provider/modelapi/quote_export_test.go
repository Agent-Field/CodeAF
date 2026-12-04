package modelapi

import "testing"

// Quote is the same quote a server admits the body on.
func TestQuoteIsTheServersAdmissionQuote(t *testing.T) {
	body := []byte(`{"model":"m","messages":[{"role":"user","content":"Hi"}],"max_tokens":100}`)
	price := func(string) (float64, float64, bool) { return 0.001, 0.01, true }
	got, ok := Quote(body, price)
	want := float64(len(body))*0.001 + 100*0.01
	if !ok || got != want {
		t.Fatalf("Quote = %v %v, want %v", got, ok, want)
	}
	if _, ok := Quote([]byte(`{}`), price); ok {
		t.Fatal("a body with no messages has no quote")
	}
}
