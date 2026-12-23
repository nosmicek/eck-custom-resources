package elasticsearch

import (
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/elastic/go-elasticsearch/v9"
	"github.com/xco-sk/eck-custom-resources/apis/es.eck/v1alpha1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/tools/record"
)

type stubTransport struct {
	status int
	body   string
}

func (s stubTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: s.status,
		Header:     http.Header{"Content-Type": []string{"application/json"}, "X-Elastic-Product": []string{"Elasticsearch"}},
		Body:       io.NopCloser(strings.NewReader(s.body)),
	}, nil
}

func clientWith(status int, body string) *elasticsearch.Client {
	c, err := elasticsearch.NewClient(elasticsearch.Config{
		Addresses: []string{"http://localhost:9200"},
		Transport: stubTransport{status: status, body: body},
	})
	if err != nil {
		panic(err)
	}
	return c
}

func TestVerifyIndexEmpty(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		body    string
		want    bool
		wantErr bool
	}{
		{"empty index", 200, `{"count":0}`, true, false},
		{"non-empty index", 200, `{"count":5}`, false, false},
		{"index_not_found 404 (issue #79 panic)", 404, `{"error":{"type":"index_not_found_exception"},"status":404}`, false, true},
		{"auth failure 403", 403, `{"error":{"type":"security_exception"},"status":403}`, false, true},
		{"200 but no count field", 200, `{}`, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("PANIC (regression of issue #79): %v", r)
				}
			}()
			got, err := VerifyIndexEmpty(clientWith(tc.status, tc.body), "some-index")
			if tc.wantErr && err == nil {
				t.Errorf("expected an error, got nil (empty=%v)", got)
			}
			if !tc.wantErr && err != nil {
				t.Errorf("unexpected error: %v", err)
			}
			if !tc.wantErr && got != tc.want {
				t.Errorf("empty = %v, want %v", got, tc.want)
			}
		})
	}
}

type recordingTransport struct {
	stubTransport
	calls *[]string
}

func (r recordingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	body, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, err
	}
	*r.calls = append(*r.calls, req.URL.Path+" "+string(body))
	return r.stubTransport.RoundTrip(req)
}

func TestUpdateIndex(t *testing.T) {
	const (
		settingsCall = `/my-index/_settings {"number_of_replicas":2,"refresh_interval":null}`
		mappingsCall = `/my-index/_mapping {"properties":{"a":{"type":"text"}}}`
	)
	cases := []struct {
		name      string
		body      string
		wantCalls []string
		wantErr   bool
	}{
		{"settings and mappings", `{"settings":{"number_of_shards":1,"number_of_replicas":2},"mappings":{"properties":{"a":{"type":"text"}}}}`, []string{settingsCall, mappingsCall}, false},
		{"settings only", `{"settings":{"number_of_replicas":2}}`, []string{settingsCall}, false},
		{"mappings only", `{"mappings":{"properties":{"a":{"type":"text"}}}}`, []string{mappingsCall}, false},
		{"neither", `{"aliases":{"my-alias":{}}}`, nil, false},
		{"settings of a wrong type", `{"settings":"x"}`, nil, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var calls []string
			esClient, err := elasticsearch.NewClient(elasticsearch.Config{
				Addresses: []string{"http://localhost:9200"},
				Transport: recordingTransport{stubTransport{status: 200, body: `{"acknowledged":true}`}, &calls},
			})
			if err != nil {
				t.Fatal(err)
			}
			index := v1alpha1.Index{ObjectMeta: metav1.ObjectMeta{Name: "my-index"}, Spec: v1alpha1.IndexSpec{Body: tc.body}}

			_, err = UpdateIndex(esClient, index, record.NewFakeRecorder(2))
			if (err != nil) != tc.wantErr {
				t.Fatalf("wantErr %v, got %v", tc.wantErr, err)
			}
			if !slices.Equal(calls, tc.wantCalls) {
				t.Errorf("expected calls %q, got %q", tc.wantCalls, calls)
			}
		})
	}
}
