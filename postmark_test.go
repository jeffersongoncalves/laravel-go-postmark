package postmark_test

import (
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"

	postmark "github.com/jeffersongoncalves/laravel-go-postmark"
)

func newApp(t *testing.T) (*laraveltest.Client, *httpclienttest.Fake) {
	t.Helper()
	client := laraveltest.New(t, laravel.Options{Packages: []laravel.Package{postmark.New()}},
		laraveltest.Env(map[string]string{"POSTMARK_TOKEN": "server-token"}))
	return client, httpclienttest.New(client)
}

func body(t *testing.T, raw []byte) postmark.Result {
	t.Helper()
	var v postmark.Result
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestSendsAndManages(t *testing.T) {
	client, fake := newApp(t)
	fake.Respond("*", httpclienttest.JSON(map[string]any{"ErrorCode": 0, "Message": "OK"}))
	ctx := client.Context()
	pm := postmark.From(ctx)
	calls := []func() (postmark.Result, error){
		func() (postmark.Result, error) {
			return pm.SendEmail(ctx, "a@x.test", []string{"b@x.test", "c@x.test"}, "Hi", "", "Hello", postmark.M{"Tag": "welcome"})
		},
		func() (postmark.Result, error) {
			return pm.SendEmailWithTemplate(ctx, "a@x.test", []string{"b@x.test"}, "welcome", postmark.M{"name": "T"}, nil)
		},
		func() (postmark.Result, error) {
			return pm.SendBatch(ctx, []postmark.M{{"From": "a@x.test", "MessageStream": "broadcast"}})
		},
		func() (postmark.Result, error) { return pm.Templates().Update(ctx, "42", postmark.M{"Subject": "New"}) },
		func() (postmark.Result, error) {
			return pm.Bounces().List(ctx, url.Values{"type": {"HardBounce"}}, 0, 0)
		},
		func() (postmark.Result, error) { return pm.Suppressions().Create(ctx, []string{" a@x.test ", ""}, "") },
		func() (postmark.Result, error) { return pm.Stats().Opens(ctx, "welcome", "", "") },
	}
	for _, call := range calls {
		if _, err := call(); err != nil {
			t.Fatal(err)
		}
	}

	sent := fake.Sent()
	email := body(t, sent[0].Body).(map[string]any)
	if sent[0].URL != "https://api.postmarkapp.com/email" || sent[0].Header.Get("X-Postmark-Server-Token") != "server-token" ||
		email["To"] != "b@x.test,c@x.test" || email["MessageStream"] != "outbound" || email["Tag"] != "welcome" || email["HtmlBody"] != nil {
		t.Errorf("email = %s %s", sent[0].URL, sent[0].Body)
	}
	if tpl := body(t, sent[1].Body).(map[string]any); tpl["TemplateAlias"] != "welcome" || tpl["TemplateId"] != nil {
		t.Errorf("template = %s", sent[1].Body)
	}
	if batch := body(t, sent[2].Body).([]any); batch[0].(map[string]any)["MessageStream"] != "broadcast" {
		t.Errorf("batch = %s", sent[2].Body)
	}
	if sent[3].Method != "PUT" || !strings.HasSuffix(sent[3].URL, "/templates/42") {
		t.Errorf("update = %s %s", sent[3].Method, sent[3].URL)
	}
	if sent[4].URL != "https://api.postmarkapp.com/bounces?count=50&offset=0&type=HardBounce" {
		t.Errorf("bounces = %s", sent[4].URL)
	}
	if !strings.HasSuffix(sent[5].URL, "/message-streams/outbound/suppressions") ||
		string(sent[5].Body) != `{"Suppressions":[{"EmailAddress":"a@x.test"}]}` {
		t.Errorf("suppressions = %s %s", sent[5].URL, sent[5].Body)
	}
	if sent[6].URL != "https://api.postmarkapp.com/stats/outbound/opens?tag=welcome" {
		t.Errorf("stats = %s", sent[6].URL)
	}
}

func TestErrors(t *testing.T) {
	client, fake := newApp(t)
	fake.Respond("*", httpclienttest.JSON(map[string]any{"ErrorCode": 300, "Message": "Invalid email request"}).WithStatus(422))
	ctx := client.Context()
	pm := postmark.From(ctx)
	var api *postmark.APIError
	if _, err := pm.Server(ctx); !errors.As(err, &api) || api.Code != 300 || api.Message != "Invalid email request" {
		t.Errorf("server = %v", err)
	}
	if _, err := pm.SendEmail(ctx, "a", []string{"b"}, "s", "", "", nil); !errors.Is(err, postmark.ErrNoBody) {
		t.Errorf("no body = %v", err)
	}
	if _, err := pm.SendBatch(ctx, nil); !errors.Is(err, postmark.ErrNoMessages) {
		t.Errorf("no messages = %v", err)
	}
	if _, err := pm.Suppressions().Delete(ctx, []string{" "}, ""); !errors.Is(err, postmark.ErrNoEmails) {
		t.Errorf("no emails = %v", err)
	}
	if len(fake.Sent()) != 1 {
		t.Errorf("sent %d requests, want 1", len(fake.Sent()))
	}
}
