package tui3

import "testing"

// TestTheChatLawReadsAPublishedEndpointListFirst pins the rung the Kenari
// incident added: a provider's own `endpoints` classification outranks
// modality inference in both directions, and a row that published none is
// judged by the modality rungs exactly as before this field existed. No id
// here is special — the law reads the list, never the name.
func TestTheChatLawReadsAPublishedEndpointListFirst(t *testing.T) {
	cases := []struct {
		name string
		row  Model
		want bool
	}{
		{
			name: "published chat with no modalities",
			row:  Model{ID: "vendor/chat-model", Endpoints: []string{"chat"}},
			want: true,
		},
		{
			name: "published chat with silent modalities",
			row:  Model{ID: "vendor/chat-model", Endpoints: []string{"chat"}, Output: []string{"text"}, Input: []string{"text"}},
			want: true,
		},
		{
			name: "published images only",
			row:  Model{ID: "vendor/picture", Endpoints: []string{"images"}, Output: []string{"image"}, Input: []string{"text"}},
			want: false,
		},
		{
			name: "published transcription only",
			row:  Model{ID: "vendor/hearing", Endpoints: []string{"audio_transcription"}, Output: []string{"text"}, Input: []string{"audio"}},
			want: false,
		},
		{
			name: "published rerank only",
			row:  Model{ID: "vendor/ranker", Endpoints: []string{"rerank"}, Output: []string{"text"}, Input: []string{"text"}},
			want: false,
		},
		{
			name: "no endpoints: modality rungs still decide",
			row:  Model{ID: "vendor/plain", Output: []string{"text"}, Input: []string{"text"}},
			want: true,
		},
		{
			name: "no endpoints: silent row still judged by name",
			row:  Model{ID: "vendor/whisper-model"},
			want: false,
		},
		{
			name: "unknown endpoint word falls through to modalities",
			row:  Model{ID: "vendor/future", Endpoints: []string{"future-service"}, Output: []string{"text"}, Input: []string{"text"}},
			want: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := chatModel(tc.row); got != tc.want {
				t.Errorf("chatModel(%+v endpoints=%v) = %v, want %v", tc.row.ID, tc.row.Endpoints, got, tc.want)
			}
		})
	}
	// The exported door agrees: ChatModels keeps the published-chat and
	// modality-chat rows, and drops every published-media row.
	rows := []Model{
		{ID: "vendor/chat-model", Endpoints: []string{"chat"}},
		{ID: "vendor/plain", Output: []string{"text"}, Input: []string{"text"}},
		{ID: "vendor/picture", Endpoints: []string{"images"}, Output: []string{"image"}, Input: []string{"text"}},
	}
	kept := ChatModels(rows)
	if len(kept) != 2 {
		t.Fatalf("ChatModels kept %d rows, want 2", len(kept))
	}
}
