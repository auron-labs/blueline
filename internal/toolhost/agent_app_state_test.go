package toolhost

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
)

func TestAppStateListsImageLayers(t *testing.T) {
	f := newInspectFixtureFrom(t, `{"version":"1","children":[
	 {"id":"shot","type":"rectangle","name":"Screenshot","x":10,"y":20,"width":50,"height":40,"fill":{"type":"image","url":"a.png","mode":"fill"}},
	 {"id":"off","type":"rectangle","width":5,"height":5,"fill":{"type":"image","url":"a.png","enabled":false}},
	 {"id":"plain","type":"rectangle","width":5,"height":5,"fill":"#FF0000"}]}`)
	docs := appStateDocuments(t, f)
	images, _ := docs[0]["images"].([]any)
	if len(images) != 1 {
		t.Fatalf("images = %v, want only the enabled image fill", docs[0]["images"])
	}
	img := images[0].(map[string]any)
	bounds := img["bounds"].(map[string]any)
	if img["id"] != "shot" || img["name"] != "Screenshot" || bounds["x"] != 10.0 || bounds["height"] != 40.0 {
		t.Errorf("image entry = %v", img)
	}
	if docs[0]["nodes"] == nil || docs[0]["filePath"] != inspectPath {
		t.Errorf("existing fields changed: %v", docs[0])
	}

	var many strings.Builder
	for i := range 30 {
		many.WriteString(`{"id":"img` + strconv.Itoa(i) + `","type":"rectangle","width":5,"height":5,"fill":{"type":"image","url":"a.png"}},`)
	}
	f = newInspectFixtureFrom(t, `{"version":"1","children":[`+strings.TrimSuffix(many.String(), ",")+`]}`)
	if got := len(appStateDocuments(t, f)[0]["images"].([]any)); got != maxListedImages {
		t.Errorf("listed %d images, want cap %d", got, maxListedImages)
	}
}

func appStateDocuments(t *testing.T, f *inspectFixture) []map[string]any {
	t.Helper()
	var out struct {
		Documents []map[string]any `json:"documents"`
	}
	if err := json.Unmarshal([]byte(resultText(t, callTool(t, f.cs, "get_app_state", map[string]any{}))), &out); err != nil {
		t.Fatal(err)
	}
	return out.Documents
}
