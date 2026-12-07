// Package postmark is a Postmark API client for Laravel for Go: sending (single, template,
// batch), templates, bounces, messages, outbound stats and suppressions.
package postmark

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"strconv"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/httpclient"
)

// Argument errors: nothing was sent.
var (
	ErrNoBody     = errors.New(`postmark: either "htmlBody" or "textBody" is required`)
	ErrNoMessages = errors.New("postmark: at least one message is required")
	ErrNoName     = errors.New(`postmark: the "name" argument is required`)
	ErrNoEmails   = errors.New("postmark: at least one email address is required")
)

// APIError is a refused call. Code is Postmark's ErrorCode (or the HTTP status), Body the whole
// JSON body.
type APIError struct {
	Code    int64
	Message string
	Body    map[string]any
}

func (e *APIError) Error() string { return "postmark: " + e.Message }

// Result is a Postmark answer (an object, or an array for batches).
type Result = any

// M is a JSON object: options, attributes, template models, batch messages.
type M = map[string]any

// Config holds the package settings.
type Config struct {
	APIURL        string // POSTMARK_API_URL, default https://api.postmarkapp.com
	Token         string // POSTMARK_TOKEN, the server token
	MessageStream string // POSTMARK_MESSAGE_STREAM, default outbound
	DefaultCount  int    // POSTMARK_DEFAULT_COUNT, page size of list calls, default 50
}

// DefaultConfig is the config without env vars.
func DefaultConfig() Config {
	return Config{APIURL: "https://api.postmarkapp.com", MessageStream: "outbound", DefaultCount: 50}
}

// Postmark is the Postmark API client.
type Postmark struct {
	configure []func(cfg *Config)
	config    Config
}

// New returns the package. configure runs after the env vars.
func New(configure ...func(cfg *Config)) *Postmark {
	cfg := DefaultConfig()
	for _, c := range configure {
		c(&cfg)
	}
	return &Postmark{configure: configure, config: cfg}
}

// WithConfig returns a client for cfg (for use without registering the package).
func WithConfig(cfg Config) *Postmark { return &Postmark{config: cfg} }

// Register reads POSTMARK_*.
func (p *Postmark) Register(app *laravel.Registrar) error {
	env := app.Env()
	cfg := DefaultConfig()
	cfg.APIURL = env.String("POSTMARK_API_URL", cfg.APIURL)
	cfg.Token = env.String("POSTMARK_TOKEN", "")
	cfg.MessageStream = env.String("POSTMARK_MESSAGE_STREAM", cfg.MessageStream)
	cfg.DefaultCount = env.Int("POSTMARK_DEFAULT_COUNT", cfg.DefaultCount)
	for _, c := range p.configure {
		c(&cfg)
	}
	p.config = cfg
	app.Services(p)
	return nil
}

// From resolves the registered service.
func From(ctx context.Context) *Postmark { return laravel.ServicesOf[*Postmark](ctx) }

func (p *Postmark) http() *httpclient.Client {
	return httpclient.BaseURL(strings.TrimRight(p.config.APIURL, "/")).AcceptJSON().
		Header("X-Postmark-Server-Token", p.config.Token)
}

func decode(res *httpclient.Response, err error) (Result, error) {
	if err != nil {
		return nil, err
	}
	var body Result
	_ = json.Unmarshal(res.Body, &body)
	if res.Failed() {
		obj, _ := body.(map[string]any)
		e := &APIError{Code: int64(res.Status), Message: fmt.Sprintf("Postmark API error (HTTP %d).", res.Status), Body: obj}
		if code, ok := obj["ErrorCode"].(float64); ok {
			e.Code = int64(code)
		}
		if message, ok := obj["Message"].(string); ok {
			e.Message = message
		}
		return nil, e
	}
	return body, nil
}

// Get reads a path.
func (p *Postmark) Get(ctx context.Context, path string, query url.Values) (Result, error) {
	return decode(p.http().Query(query).Get(ctx, path))
}

// Post writes to a path.
func (p *Postmark) Post(ctx context.Context, path string, body any) (Result, error) {
	return decode(p.http().JSON(body).Post(ctx, path))
}

// Put replaces at a path.
func (p *Postmark) Put(ctx context.Context, path string, body any) (Result, error) {
	return decode(p.http().JSON(body).Put(ctx, path))
}

// Delete deletes at a path.
func (p *Postmark) Delete(ctx context.Context, path string) (Result, error) {
	return decode(p.http().Delete(ctx, path))
}

func (p *Postmark) page(count, offset int, filters url.Values) url.Values {
	if count == 0 {
		count = p.config.DefaultCount
	}
	query := url.Values{"count": {strconv.Itoa(count)}, "offset": {strconv.Itoa(offset)}}
	for k, v := range filters {
		query[k] = v
	}
	return query
}

// Server returns the server this token belongs to.
func (p *Postmark) Server(ctx context.Context) (Result, error) { return p.Get(ctx, "/server", nil) }

// SendEmail sends one email. At least one of htmlBody/textBody ("" = absent). options adds or
// overrides fields, such as Cc, Tag, ReplyTo, Attachments or MessageStream.
func (p *Postmark) SendEmail(ctx context.Context, from string, to []string, subject, htmlBody, textBody string, options M) (Result, error) {
	if htmlBody == "" && textBody == "" {
		return nil, ErrNoBody
	}
	payload := M{"From": from, "To": strings.Join(to, ","), "Subject": subject, "MessageStream": p.config.MessageStream}
	if htmlBody != "" {
		payload["HtmlBody"] = htmlBody
	}
	if textBody != "" {
		payload["TextBody"] = textBody
	}
	maps.Copy(payload, options)
	return p.Post(ctx, "/email", payload)
}

// templateKey is TemplateId for a numeric template, else TemplateAlias.
func templateKey(template string) (string, any) {
	if id, err := strconv.ParseInt(template, 10, 64); err == nil {
		return "TemplateId", id
	}
	return "TemplateAlias", template
}

// SendEmailWithTemplate sends one email from a template: a numeric id or an alias.
func (p *Postmark) SendEmailWithTemplate(ctx context.Context, from string, to []string, template string, model, options M) (Result, error) {
	if model == nil {
		model = M{}
	}
	payload := M{"From": from, "To": strings.Join(to, ","), "TemplateModel": model, "MessageStream": p.config.MessageStream}
	key, value := templateKey(template)
	payload[key] = value
	maps.Copy(payload, options)
	return p.Post(ctx, "/email/withTemplate", payload)
}

func (p *Postmark) withStream(messages []M) ([]M, error) {
	if len(messages) == 0 {
		return nil, ErrNoMessages
	}
	out := make([]M, len(messages))
	for i, message := range messages {
		out[i] = M{"MessageStream": p.config.MessageStream}
		maps.Copy(out[i], message)
	}
	return out, nil
}

// SendBatch sends up to 500 messages, each a SendEmail-style object.
func (p *Postmark) SendBatch(ctx context.Context, messages []M) (Result, error) {
	list, err := p.withStream(messages)
	if err != nil {
		return nil, err
	}
	return p.Post(ctx, "/email/batch", list)
}

// SendBatchWithTemplates sends up to 500 template messages.
func (p *Postmark) SendBatchWithTemplates(ctx context.Context, messages []M) (Result, error) {
	list, err := p.withStream(messages)
	if err != nil {
		return nil, err
	}
	return p.Post(ctx, "/email/batchWithTemplates", M{"Messages": list})
}

// Templates is /templates.
func (p *Postmark) Templates() Templates { return Templates{p} }

// Bounces is /bounces.
func (p *Postmark) Bounces() Bounces { return Bounces{p} }

// Messages is /messages.
func (p *Postmark) Messages() Messages { return Messages{p} }

// Stats is /stats/outbound.
func (p *Postmark) Stats() Stats { return Stats{p} }

// Suppressions is /message-streams/{stream}/suppressions.
func (p *Postmark) Suppressions() Suppressions { return Suppressions{p} }

// Templates manages templates (a numeric id or an alias).
type Templates struct{ p *Postmark }

// List lists templates; templateType Standard, Layout or All ("" = any); count 0 = the default.
func (t Templates) List(ctx context.Context, count, offset int, templateType string) (Result, error) {
	if count == 0 {
		count = t.p.config.DefaultCount
	}
	query := url.Values{"Count": {strconv.Itoa(count)}, "Offset": {strconv.Itoa(offset)}}
	if templateType != "" {
		query.Set("TemplateType", templateType)
	}
	return t.p.Get(ctx, "/templates", query)
}

// Get returns one template.
func (t Templates) Get(ctx context.Context, template string) (Result, error) {
	return t.p.Get(ctx, "/templates/"+template, nil)
}

// Create creates a template; attributes adds fields such as HtmlBody, TextBody, Alias.
func (t Templates) Create(ctx context.Context, name, subject string, attributes M) (Result, error) {
	if name == "" {
		return nil, ErrNoName
	}
	payload := M{"Name": name, "Subject": subject}
	maps.Copy(payload, attributes)
	return t.p.Post(ctx, "/templates", payload)
}

// Update changes a template.
func (t Templates) Update(ctx context.Context, template string, attributes M) (Result, error) {
	return t.p.Put(ctx, "/templates/"+template, attributes)
}

// Delete deletes a template.
func (t Templates) Delete(ctx context.Context, template string) (Result, error) {
	return t.p.Delete(ctx, "/templates/"+template)
}

// Bounces reads and reactivates bounces.
type Bounces struct{ p *Postmark }

// List lists bounces; filters such as type, inactive, emailFilter, tag, fromdate.
func (b Bounces) List(ctx context.Context, filters url.Values, count, offset int) (Result, error) {
	return b.p.Get(ctx, "/bounces", b.p.page(count, offset, filters))
}

// Get returns one bounce.
func (b Bounces) Get(ctx context.Context, id int64) (Result, error) {
	return b.p.Get(ctx, fmt.Sprintf("/bounces/%d", id), nil)
}

// Dump returns the raw source of the bounce.
func (b Bounces) Dump(ctx context.Context, id int64) (Result, error) {
	return b.p.Get(ctx, fmt.Sprintf("/bounces/%d/dump", id), nil)
}

// Activate reactivates the address so it can receive email again.
func (b Bounces) Activate(ctx context.Context, id int64) (Result, error) {
	return b.p.Put(ctx, fmt.Sprintf("/bounces/%d/activate", id), M{})
}

// DeliveryStats returns the delivery stats.
func (b Bounces) DeliveryStats(ctx context.Context) (Result, error) {
	return b.p.Get(ctx, "/deliverystats", nil)
}

// Messages searches sent and received messages.
type Messages struct{ p *Postmark }

// Outbound lists outbound messages; filters such as recipient, fromemail, tag, status.
func (m Messages) Outbound(ctx context.Context, filters url.Values, count, offset int) (Result, error) {
	return m.p.Get(ctx, "/messages/outbound", m.p.page(count, offset, filters))
}

// Inbound lists inbound messages.
func (m Messages) Inbound(ctx context.Context, filters url.Values, count, offset int) (Result, error) {
	return m.p.Get(ctx, "/messages/inbound", m.p.page(count, offset, filters))
}

// Get returns an outbound message's details.
func (m Messages) Get(ctx context.Context, id string) (Result, error) {
	return m.p.Get(ctx, "/messages/outbound/"+id+"/details", nil)
}

// InboundDetails returns an inbound message's details.
func (m Messages) InboundDetails(ctx context.Context, id string) (Result, error) {
	return m.p.Get(ctx, "/messages/inbound/"+id+"/details", nil)
}

// Stats reads outbound stats. Every call takes a tag and YYYY-MM-DD dates ("" = left out).
type Stats struct{ p *Postmark }

func (s Stats) query(ctx context.Context, suffix, tag, from, to string) (Result, error) {
	query := url.Values{}
	for k, v := range map[string]string{"tag": tag, "fromdate": from, "todate": to} {
		if v != "" {
			query.Set(k, v)
		}
	}
	return s.p.Get(ctx, "/stats/outbound"+suffix, query)
}

// Overview returns the outbound overview.
func (s Stats) Overview(ctx context.Context, tag, from, to string) (Result, error) {
	return s.query(ctx, "", tag, from, to)
}

// Sends returns sent counts.
func (s Stats) Sends(ctx context.Context, tag, from, to string) (Result, error) {
	return s.query(ctx, "/sends", tag, from, to)
}

// Bounces returns bounce counts.
func (s Stats) Bounces(ctx context.Context, tag, from, to string) (Result, error) {
	return s.query(ctx, "/bounces", tag, from, to)
}

// Opens returns open counts.
func (s Stats) Opens(ctx context.Context, tag, from, to string) (Result, error) {
	return s.query(ctx, "/opens", tag, from, to)
}

// Clicks returns click counts.
func (s Stats) Clicks(ctx context.Context, tag, from, to string) (Result, error) {
	return s.query(ctx, "/clicks", tag, from, to)
}

// Spam returns spam complaint counts.
func (s Stats) Spam(ctx context.Context, tag, from, to string) (Result, error) {
	return s.query(ctx, "/spam", tag, from, to)
}

// Suppressions manages a stream's suppressions; stream "" = POSTMARK_MESSAGE_STREAM.
type Suppressions struct{ p *Postmark }

func (s Suppressions) path(stream, suffix string) string {
	if stream == "" {
		stream = s.p.config.MessageStream
	}
	return "/message-streams/" + stream + "/suppressions" + suffix
}

func suppressionPayload(emails []string) (M, error) {
	var list []M
	for _, email := range emails {
		if email = strings.TrimSpace(email); email != "" {
			list = append(list, M{"EmailAddress": email})
		}
	}
	if len(list) == 0 {
		return nil, ErrNoEmails
	}
	return M{"Suppressions": list}, nil
}

// List dumps the stream's suppressions.
func (s Suppressions) List(ctx context.Context, stream string) (Result, error) {
	return s.p.Get(ctx, s.path(stream, "/dump"), nil)
}

// Create suppresses addresses (blank ones are skipped).
func (s Suppressions) Create(ctx context.Context, emails []string, stream string) (Result, error) {
	body, err := suppressionPayload(emails)
	if err != nil {
		return nil, err
	}
	return s.p.Post(ctx, s.path(stream, ""), body)
}

// Delete lifts suppressions.
func (s Suppressions) Delete(ctx context.Context, emails []string, stream string) (Result, error) {
	body, err := suppressionPayload(emails)
	if err != nil {
		return nil, err
	}
	return s.p.Post(ctx, s.path(stream, "/delete"), body)
}
