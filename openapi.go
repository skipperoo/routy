package routy

import (
	"encoding/json"
	"net/http"
	"os"
	"reflect"
	"strconv"
	"strings"
	"time"
)

// ---------- route metadata ----------

// Doc is optional OpenAPI metadata attached to a handler.
// Request and Response take a sample value (e.g. User{} or []User{}):
// only its type is used, via reflection, to build a JSON schema.
type Doc struct {
	Summary     string
	Description string
	Tags        []string
	Request     any
	Response    any
	Status      int // success status, default 200
}

type route struct {
	Method string // "" means any method
	Path   string // OpenAPI-style path, e.g. /users/{id}
	Doc    *Doc
}

// RouteOption customises a handler registration.
type RouteOption func(*handler)

// WithDoc attaches OpenAPI metadata to a handler.
func WithDoc(d Doc) RouteOption { return func(h *handler) { h.doc = &d } }

// finalized is what Finalize returns: a plain http.Handler that also
// remembers its routes, so a parent router can merge them for the spec.
type finalized struct {
	http.Handler
	routes []route
}

// parsePattern turns a ServeMux pattern ("GET /users/{id...}") into
// an OpenAPI method + path.
func parsePattern(p string) (method, path string) {
	if i := strings.IndexByte(p, ' '); i > 0 {
		method, p = p[:i], strings.TrimSpace(p[i+1:])
	}
	if i := strings.IndexByte(p, '/'); i > 0 { // drop host, if any
		p = p[i:]
	}
	p = strings.ReplaceAll(p, "{$}", "")
	p = strings.ReplaceAll(p, "...}", "}")
	return method, p
}

// ---------- docs config ----------

// DocsConfig controls the /openapi.json endpoint and the interactive UI.
type DocsConfig struct {
	Enabled bool
	Path    string // UI path, default /docs; spec served at <Path>/openapi.json
	Title   string
	Version string
	UI      string // "scalar" (default, Postman-like client) or "swagger"
}

// DocsFromEnv reads ROUTY_DOCS_ENABLED, ROUTY_DOCS_PATH, ROUTY_DOCS_TITLE,
// ROUTY_DOCS_VERSION and ROUTY_DOCS_UI.
func DocsFromEnv() DocsConfig {
	on, _ := strconv.ParseBool(os.Getenv("ROUTY_DOCS_ENABLED"))
	return DocsConfig{
		Enabled: on,
		Path:    os.Getenv("ROUTY_DOCS_PATH"),
		Title:   os.Getenv("ROUTY_DOCS_TITLE"),
		Version: os.Getenv("ROUTY_DOCS_VERSION"),
		UI:      os.Getenv("ROUTY_DOCS_UI"),
	}
}

// EnableDocs serves the spec and UI when cfg.Enabled is true; otherwise no-op.
// Call it on the top-level router, before Finalize.
func (r *Router) EnableDocs(cfg DocsConfig) *Router {
	if !cfg.Enabled {
		return r
	}
	if cfg.Path == "" {
		cfg.Path = "/docs"
	}
	cfg.Path = "/" + strings.Trim(cfg.Path, "/")
	if cfg.Title == "" {
		cfg.Title = "API"
	}
	if cfg.Version == "" {
		cfg.Version = "0.0.0"
	}
	r.docs = &cfg
	return r
}

func (r *Router) registerDocs(routes []route) {
	cfg := r.docs
	specURL := cfg.Path + "/openapi.json"
	spec, _ := json.MarshalIndent(buildSpec(cfg, routes), "", "  ")

	r.r.HandleFunc("GET "+specURL, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(spec)
	})
	page := scalarPage
	if cfg.UI == "swagger" {
		page = swaggerPage
	}
	page = strings.NewReplacer("{{TITLE}}", cfg.Title, "{{SPEC}}", specURL).Replace(page)
	r.r.HandleFunc("GET "+cfg.Path, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(page))
	})
}

const scalarPage = `<!doctype html><html><head><meta charset="utf-8"><title>{{TITLE}}</title></head>
<body><div id="app"></div>
<script src="https://cdn.jsdelivr.net/npm/@scalar/api-reference"></script>
<script>Scalar.createApiReference('#app', { url: '{{SPEC}}' })</script></body></html>`

const swaggerPage = `<!doctype html><html><head><meta charset="utf-8"><title>{{TITLE}}</title>
<link rel="stylesheet" href="https://cdn.jsdelivr.net/npm/swagger-ui-dist@5/swagger-ui.css"></head>
<body><div id="ui"></div>
<script src="https://cdn.jsdelivr.net/npm/swagger-ui-dist@5/swagger-ui-bundle.js"></script>
<script>SwaggerUIBundle({ url: '{{SPEC}}', dom_id: '#ui' })</script></body></html>`

// ---------- spec generation ----------

func buildSpec(cfg *DocsConfig, routes []route) map[string]any {
	paths := map[string]map[string]any{}
	for _, rt := range routes {
		methods := []string{rt.Method}
		if rt.Method == "" { // pattern without method matches everything
			methods = []string{"GET", "POST", "PUT", "PATCH", "DELETE"}
		}
		for _, m := range methods {
			if paths[rt.Path] == nil {
				paths[rt.Path] = map[string]any{}
			}
			paths[rt.Path][strings.ToLower(m)] = operation(rt)
		}
	}
	return map[string]any{
		"openapi": "3.0.3",
		"info":    map[string]any{"title": cfg.Title, "version": cfg.Version},
		"paths":   paths,
	}
}

func operation(rt route) map[string]any {
	op := map[string]any{}
	var params []any
	for _, seg := range strings.Split(rt.Path, "/") {
		if strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}") {
			params = append(params, map[string]any{
				"name": seg[1 : len(seg)-1], "in": "path", "required": true,
				"schema": map[string]any{"type": "string"},
			})
		}
	}
	if params != nil {
		op["parameters"] = params
	}
	status, resp := "200", map[string]any{"description": "OK"}
	if d := rt.Doc; d != nil {
		if d.Summary != "" {
			op["summary"] = d.Summary
		}
		if d.Description != "" {
			op["description"] = d.Description
		}
		if len(d.Tags) > 0 {
			op["tags"] = d.Tags
		}
		if d.Request != nil {
			op["requestBody"] = map[string]any{"required": true, "content": jsonContent(d.Request)}
		}
		if d.Status != 0 {
			status = strconv.Itoa(d.Status)
		}
		if d.Response != nil {
			resp["content"] = jsonContent(d.Response)
		}
	}
	op["responses"] = map[string]any{status: resp}
	return op
}

func jsonContent(v any) map[string]any {
	return map[string]any{"application/json": map[string]any{"schema": schemaOf(reflect.TypeOf(v))}}
}

var timeType = reflect.TypeOf(time.Time{})

// schemaOf builds a JSON schema from a Go type, honouring `json` tags.
func schemaOf(t reflect.Type) map[string]any {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == timeType {
		return map[string]any{"type": "string", "format": "date-time"}
	}
	switch t.Kind() {
	case reflect.Bool:
		return map[string]any{"type": "boolean"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return map[string]any{"type": "integer"}
	case reflect.Float32, reflect.Float64:
		return map[string]any{"type": "number"}
	case reflect.String:
		return map[string]any{"type": "string"}
	case reflect.Slice, reflect.Array:
		return map[string]any{"type": "array", "items": schemaOf(t.Elem())}
	case reflect.Map:
		return map[string]any{"type": "object", "additionalProperties": schemaOf(t.Elem())}
	case reflect.Struct:
		props, required := map[string]any{}, []string{}
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			if !f.IsExported() {
				continue
			}
			name, opts, _ := strings.Cut(f.Tag.Get("json"), ",")
			if name == "-" {
				continue
			}
			if name == "" {
				name = f.Name
			}
			props[name] = schemaOf(f.Type)
			if !strings.Contains(opts, "omitempty") && f.Type.Kind() != reflect.Pointer {
				required = append(required, name)
			}
		}
		s := map[string]any{"type": "object", "properties": props}
		if len(required) > 0 {
			s["required"] = required
		}
		return s
	}
	return map[string]any{} // interface{} etc.: any value
}
