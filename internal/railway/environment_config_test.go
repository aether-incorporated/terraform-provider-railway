package railway

import (
	"encoding/json"
	"testing"
)

func TestBucketLifecyclePatchWireFormat(t *testing.T) {
	tests := map[string]struct {
		patch EnvironmentConfig
		want  string
	}{
		"create clears deletion": {
			patch: CreateBucketPatch("bucket-id", "ams"),
			want:  `{"buckets":{"bucket-id":{"region":"ams","isCreated":true,"isDeleted":false}}}`,
		},
		"delete clears creation": {
			patch: DeleteBucketPatch("bucket-id"),
			want:  `{"buckets":{"bucket-id":{"isCreated":false,"isDeleted":true}}}`,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			payload, err := json.Marshal(test.patch)
			if err != nil {
				t.Fatalf("marshal environment patch: %v", err)
			}
			if string(payload) != test.want {
				t.Fatalf("unexpected environment patch: got %s, want %s", payload, test.want)
			}
		})
	}
}

func TestVolumePatchWireFormats(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		patch EnvironmentConfig
		want  string
	}{
		{
			name:  "create with size",
			patch: CreateVolumePatch("volume-id", 5000),
			want:  `{"volumes":{"volume-id":{"sizeMB":5000,"isCreated":true}}}`,
		},
		{
			name:  "resize",
			patch: ResizeVolumePatch("volume-id", 10000),
			want:  `{"volumes":{"volume-id":{"sizeMB":10000}}}`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got, err := json.Marshal(test.patch)
			if err != nil {
				t.Fatalf("marshal patch: %v", err)
			}
			if string(got) != test.want {
				t.Fatalf("unexpected patch:\nwant: %s\n got: %s", test.want, got)
			}
		})
	}
}

func TestSharedVariablePatchWireFormat(t *testing.T) {
	for _, tc := range []struct {
		patch EnvironmentConfig
		want  string
	}{
		{SealedSharedVariablePatch("API_KEY", "synthetic"), `{"sharedVariables":{"API_KEY":{"value":"synthetic","isSealed":true}}}`},
		{DeleteSharedVariablePatch("API_KEY"), `{"sharedVariables":{"API_KEY":null}}`},
	} {
		got, err := json.Marshal(tc.patch)
		if err != nil || string(got) != tc.want {
			t.Fatalf("shared variable patch differs: %s (%v)", got, err)
		}
	}
}
