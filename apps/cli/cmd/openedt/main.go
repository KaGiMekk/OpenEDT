package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	client := &Client{
		BaseURL:     strings.TrimRight(getenv("OPENEDT_API_URL", "http://localhost:8080"), "/"),
		APIKey:      strings.TrimSpace(os.Getenv("OPENEDT_API_KEY")),
		ActorID:     getenv("OPENEDT_ACTOR_ID", "00000000-0000-0000-0000-000000000001"),
		ActorEmail:  getenv("OPENEDT_ACTOR_EMAIL", "dev@openedt.local"),
		ActorName:   getenv("OPENEDT_ACTOR_NAME", "OpenEDT Dev"),
		AuthSubject: strings.TrimSpace(os.Getenv("OPENEDT_AUTH_SUBJECT")),
		HTTP:        &http.Client{Timeout: 15 * time.Second},
	}

	var err error
	switch os.Args[1] {
	case "health":
		err = client.Get("/healthz")
	case "create-org":
		err = createOrg(client, os.Args[2:])
	case "create-project":
		err = createProject(client, os.Args[2:])
	case "create-node":
		err = createNode(client, os.Args[2:])
	case "impact":
		err = impact(client, os.Args[2:])
	case "coverage":
		err = coverage(client, os.Args[2:])
	case "quality":
		err = quality(client, os.Args[2:])
	case "create-route":
		err = createRoute(client, os.Args[2:])
	case "record-inspection":
		err = recordInspection(client, os.Args[2:])
	case "create-baseline":
		err = createBaseline(client, os.Args[2:])
	case "sign-baseline":
		err = signBaseline(client, os.Args[2:])
	case "compare-baselines":
		err = compareBaselines(client, os.Args[2:])
	case "export-graph":
		err = exportGraph(client, os.Args[2:])
	case "export-traceability":
		err = exportTraceability(client, os.Args[2:])
	case "export-impact":
		err = exportImpact(client, os.Args[2:])
	case "export-artifacts":
		err = exportArtifacts(client, os.Args[2:])
	case "export-baselines":
		err = exportBaselines(client, os.Args[2:])
	case "import-manifest":
		err = importManifest(client, os.Args[2:])
	case "commit-import":
		err = commitImport(client, os.Args[2:])
	case "create-api-key":
		err = createAPIKey(client, os.Args[2:])
	case "list-api-keys":
		err = listAPIKeys(client, os.Args[2:])
	case "revoke-api-key":
		err = revokeAPIKey(client, os.Args[2:])
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

type Client struct {
	BaseURL     string
	APIKey      string
	ActorID     string
	ActorEmail  string
	ActorName   string
	AuthSubject string
	HTTP        *http.Client
}

func (c *Client) Get(path string) error {
	req, err := http.NewRequest(http.MethodGet, c.BaseURL+path, nil)
	if err != nil {
		return err
	}
	return c.do(req)
}

func (c *Client) Download(path string, outputPath string) error {
	req, err := http.NewRequest(http.MethodGet, c.BaseURL+path, nil)
	if err != nil {
		return err
	}
	c.addDevAuth(req)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode >= 400 {
		return fmt.Errorf("%s: %s", resp.Status, strings.TrimSpace(string(body)))
	}
	if strings.TrimSpace(outputPath) == "" {
		fmt.Print(string(body))
		return nil
	}
	if err := os.WriteFile(outputPath, body, 0o644); err != nil {
		return err
	}
	fmt.Println(outputPath)
	return nil
}

func (c *Client) Post(path string, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, c.BaseURL+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	return c.do(req)
}

func (c *Client) PostRawJSON(path string, payload []byte) error {
	req, err := http.NewRequest(http.MethodPost, c.BaseURL+path, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	return c.do(req)
}

func (c *Client) do(req *http.Request) error {
	c.addDevAuth(req)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode >= 400 {
		return fmt.Errorf("%s: %s", resp.Status, strings.TrimSpace(string(body)))
	}
	if json.Valid(body) {
		var pretty bytes.Buffer
		if err := json.Indent(&pretty, body, "", "  "); err == nil {
			fmt.Println(pretty.String())
			return nil
		}
	}
	fmt.Println(string(body))
	return nil
}

func (c *Client) addDevAuth(req *http.Request) {
	if strings.TrimSpace(c.APIKey) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(c.APIKey))
		return
	}
	if strings.TrimSpace(c.ActorID) == "" {
		return
	}
	req.Header.Set("X-OpenEDT-Actor-ID", c.ActorID)
	if strings.TrimSpace(c.ActorEmail) != "" {
		req.Header.Set("X-OpenEDT-User-Email", c.ActorEmail)
	}
	if strings.TrimSpace(c.ActorName) != "" {
		req.Header.Set("X-OpenEDT-User-Name", c.ActorName)
	}
	if strings.TrimSpace(c.AuthSubject) != "" {
		req.Header.Set("X-OpenEDT-Auth-Subject", c.AuthSubject)
	}
}

func createOrg(client *Client, args []string) error {
	fs := flag.NewFlagSet("create-org", flag.ExitOnError)
	slug := fs.String("slug", "", "organization slug")
	name := fs.String("name", "", "organization name")
	_ = fs.Parse(args)
	return client.Post("/api/v1/orgs", map[string]any{"slug": *slug, "name": *name})
}

func createProject(client *Client, args []string) error {
	fs := flag.NewFlagSet("create-project", flag.ExitOnError)
	orgID := fs.String("org-id", "", "organization ID")
	key := fs.String("key", "", "project key")
	name := fs.String("name", "", "project name")
	description := fs.String("description", "", "project description")
	unitSystem := fs.String("unit-system", "SI", "SI, US, or mixed")
	_ = fs.Parse(args)
	return client.Post("/api/v1/projects", map[string]any{
		"org_id":      *orgID,
		"key":         *key,
		"name":        *name,
		"description": *description,
		"unit_system": *unitSystem,
	})
}

func createNode(client *Client, args []string) error {
	fs := flag.NewFlagSet("create-node", flag.ExitOnError)
	projectID := fs.String("project-id", "", "project ID")
	nodeType := fs.String("type", "", "OpenEDT node type")
	externalKey := fs.String("external-key", "", "external key")
	title := fs.String("title", "", "node title")
	status := fs.String("status", "draft", "node lifecycle status")
	_ = fs.Parse(args)
	return client.Post("/api/v1/projects/"+*projectID+"/nodes", map[string]any{
		"node_type":    *nodeType,
		"external_key": *externalKey,
		"title":        *title,
		"status":       *status,
		"properties":   map[string]any{},
	})
}

func impact(client *Client, args []string) error {
	fs := flag.NewFlagSet("impact", flag.ExitOnError)
	projectID := fs.String("project-id", "", "project ID")
	startNodeID := fs.String("start-node-id", "", "start node ID")
	maxDepth := fs.Int("max-depth", 4, "maximum graph depth")
	direction := fs.String("direction", "both", "out, in, or both")
	_ = fs.Parse(args)
	return client.Post("/api/v1/projects/"+*projectID+"/impact", map[string]any{
		"start_node_id": *startNodeID,
		"max_depth":     *maxDepth,
		"direction":     *direction,
		"include_paths": true,
	})
}

func coverage(client *Client, args []string) error {
	fs := flag.NewFlagSet("coverage", flag.ExitOnError)
	projectID := fs.String("project-id", "", "project ID")
	_ = fs.Parse(args)
	return client.Get("/api/v1/projects/" + *projectID + "/requirements/coverage")
}

func quality(client *Client, args []string) error {
	fs := flag.NewFlagSet("quality", flag.ExitOnError)
	projectID := fs.String("project-id", "", "project ID")
	_ = fs.Parse(args)
	return client.Get("/api/v1/projects/" + *projectID + "/quality/summary")
}

func createRoute(client *Client, args []string) error {
	fs := flag.NewFlagSet("create-route", flag.ExitOnError)
	projectID := fs.String("project-id", "", "project ID")
	filePath := fs.String("file", "", "manufacturing route JSON file")
	_ = fs.Parse(args)
	body, err := os.ReadFile(*filePath)
	if err != nil {
		return err
	}
	return client.PostRawJSON("/api/v1/projects/"+*projectID+"/manufacturing-routes", body)
}

func recordInspection(client *Client, args []string) error {
	fs := flag.NewFlagSet("record-inspection", flag.ExitOnError)
	projectID := fs.String("project-id", "", "project ID")
	filePath := fs.String("file", "", "inspection result JSON file")
	_ = fs.Parse(args)
	body, err := os.ReadFile(*filePath)
	if err != nil {
		return err
	}
	return client.PostRawJSON("/api/v1/projects/"+*projectID+"/inspection-results", body)
}

func createBaseline(client *Client, args []string) error {
	fs := flag.NewFlagSet("create-baseline", flag.ExitOnError)
	projectID := fs.String("project-id", "", "project ID")
	name := fs.String("name", "", "baseline name")
	baselineType := fs.String("type", "design_review", "baseline type")
	description := fs.String("description", "", "baseline description")
	_ = fs.Parse(args)
	return client.Post("/api/v1/projects/"+*projectID+"/baselines", map[string]any{
		"name":          *name,
		"baseline_type": *baselineType,
		"description":   *description,
	})
}

func signBaseline(client *Client, args []string) error {
	fs := flag.NewFlagSet("sign-baseline", flag.ExitOnError)
	projectID := fs.String("project-id", "", "project ID")
	baselineID := fs.String("baseline-id", "", "baseline ID")
	decision := fs.String("decision", "approved", "approved or rejected")
	comment := fs.String("comment", "", "review comment")
	_ = fs.Parse(args)
	return client.Post("/api/v1/projects/"+*projectID+"/baselines/"+*baselineID+"/sign", map[string]any{
		"decision": *decision,
		"comment":  *comment,
	})
}

func compareBaselines(client *Client, args []string) error {
	fs := flag.NewFlagSet("compare-baselines", flag.ExitOnError)
	projectID := fs.String("project-id", "", "project ID")
	sourceID := fs.String("source-id", "", "source baseline ID")
	targetID := fs.String("target-id", "", "target baseline ID")
	_ = fs.Parse(args)
	return client.Get("/api/v1/projects/" + *projectID + "/baselines/" + *sourceID + "/compare?target_baseline_id=" + url.QueryEscape(*targetID))
}

func exportGraph(client *Client, args []string) error {
	fs := flag.NewFlagSet("export-graph", flag.ExitOnError)
	projectID := fs.String("project-id", "", "project ID")
	format := fs.String("format", "jsonl", "jsonl, nodes_csv, or edges_csv")
	output := fs.String("output", "", "output file path; stdout when omitted")
	_ = fs.Parse(args)
	query := url.Values{}
	query.Set("format", *format)
	return client.Download("/api/v1/projects/"+*projectID+"/exports/graph?"+query.Encode(), *output)
}

func exportTraceability(client *Client, args []string) error {
	fs := flag.NewFlagSet("export-traceability", flag.ExitOnError)
	projectID := fs.String("project-id", "", "project ID")
	format := fs.String("format", "csv", "csv or markdown")
	output := fs.String("output", "", "output file path; stdout when omitted")
	_ = fs.Parse(args)
	query := url.Values{}
	query.Set("format", *format)
	return client.Download("/api/v1/projects/"+*projectID+"/exports/traceability?"+query.Encode(), *output)
}

func exportImpact(client *Client, args []string) error {
	fs := flag.NewFlagSet("export-impact", flag.ExitOnError)
	projectID := fs.String("project-id", "", "project ID")
	startNodeID := fs.String("start-node-id", "", "start node ID")
	maxDepth := fs.Int("max-depth", 4, "maximum graph depth")
	direction := fs.String("direction", "both", "out, in, or both")
	format := fs.String("format", "markdown", "markdown or json")
	output := fs.String("output", "", "output file path; stdout when omitted")
	_ = fs.Parse(args)
	query := url.Values{}
	query.Set("start_node_id", *startNodeID)
	query.Set("max_depth", fmt.Sprint(*maxDepth))
	query.Set("direction", *direction)
	query.Set("format", *format)
	return client.Download("/api/v1/projects/"+*projectID+"/exports/impact?"+query.Encode(), *output)
}

func exportArtifacts(client *Client, args []string) error {
	fs := flag.NewFlagSet("export-artifacts", flag.ExitOnError)
	projectID := fs.String("project-id", "", "project ID")
	output := fs.String("output", "", "output file path; stdout when omitted")
	_ = fs.Parse(args)
	return client.Download("/api/v1/projects/"+*projectID+"/exports/artifacts", *output)
}

func exportBaselines(client *Client, args []string) error {
	fs := flag.NewFlagSet("export-baselines", flag.ExitOnError)
	projectID := fs.String("project-id", "", "project ID")
	output := fs.String("output", "", "output file path; stdout when omitted")
	_ = fs.Parse(args)
	return client.Download("/api/v1/projects/"+*projectID+"/exports/baselines", *output)
}

func importManifest(client *Client, args []string) error {
	fs := flag.NewFlagSet("import-manifest", flag.ExitOnError)
	projectID := fs.String("project-id", "", "project ID")
	filePath := fs.String("file", "", "manifest JSON file")
	_ = fs.Parse(args)
	body, err := os.ReadFile(*filePath)
	if err != nil {
		return err
	}
	return client.PostRawJSON("/api/v1/projects/"+*projectID+"/imports", body)
}

func commitImport(client *Client, args []string) error {
	fs := flag.NewFlagSet("commit-import", flag.ExitOnError)
	projectID := fs.String("project-id", "", "project ID")
	importID := fs.String("import-id", "", "import preview ID")
	_ = fs.Parse(args)
	return client.Post("/api/v1/projects/"+*projectID+"/imports/"+*importID+"/commit", map[string]any{})
}

func createAPIKey(client *Client, args []string) error {
	fs := flag.NewFlagSet("create-api-key", flag.ExitOnError)
	projectID := fs.String("project-id", "", "project ID")
	name := fs.String("name", "", "API key name")
	scopes := fs.String("scopes", "", "comma-separated scopes; defaults to service-account scopes")
	_ = fs.Parse(args)
	payload := map[string]any{"name": *name}
	if strings.TrimSpace(*scopes) != "" {
		payload["scopes"] = splitCSV(*scopes)
	}
	return client.Post("/api/v1/projects/"+*projectID+"/api-keys", payload)
}

func listAPIKeys(client *Client, args []string) error {
	fs := flag.NewFlagSet("list-api-keys", flag.ExitOnError)
	projectID := fs.String("project-id", "", "project ID")
	_ = fs.Parse(args)
	return client.Get("/api/v1/projects/" + *projectID + "/api-keys")
}

func revokeAPIKey(client *Client, args []string) error {
	fs := flag.NewFlagSet("revoke-api-key", flag.ExitOnError)
	projectID := fs.String("project-id", "", "project ID")
	apiKeyID := fs.String("api-key-id", "", "API key ID")
	_ = fs.Parse(args)
	req, err := http.NewRequest(http.MethodDelete, client.BaseURL+"/api/v1/projects/"+*projectID+"/api-keys/"+*apiKeyID, nil)
	if err != nil {
		return err
	}
	return client.do(req)
}

func usage() {
	fmt.Fprintln(os.Stderr, `OpenEDT CLI

Usage:
  openedt health
  openedt create-org --slug open-lab --name "Open Lab"
  openedt create-project --org-id UUID --key DRONE --name "Drone Mount"
  openedt create-node --project-id UUID --type requirement --external-key REQ-001 --title "Axial load" --status approved
  openedt impact --project-id UUID --start-node-id UUID --max-depth 4
  openedt coverage --project-id UUID
  openedt quality --project-id UUID
  openedt create-route --project-id UUID --file route.json
  openedt record-inspection --project-id UUID --file inspection-result.json
  openedt create-baseline --project-id UUID --name "Design Review" --type design_review
  openedt sign-baseline --project-id UUID --baseline-id UUID --decision approved --comment "Design review accepted"
  openedt compare-baselines --project-id UUID --source-id UUID --target-id UUID
  openedt export-graph --project-id UUID --format jsonl --output graph.jsonl
  openedt export-traceability --project-id UUID --format csv --output traceability.csv
  openedt export-impact --project-id UUID --start-node-id UUID --format markdown --output impact.md
  openedt export-artifacts --project-id UUID --output artifact-manifest.json
  openedt export-baselines --project-id UUID --output baseline-manifest.json
  openedt import-manifest --project-id UUID --file manifest.json
  openedt commit-import --project-id UUID --import-id UUID
  openedt create-api-key --project-id UUID --name "CI import bot" --scopes project.read,graph.write
  openedt list-api-keys --project-id UUID
  openedt revoke-api-key --project-id UUID --api-key-id UUID

Environment:
  OPENEDT_API_URL defaults to http://localhost:8080
  OPENEDT_API_KEY uses bearer-token auth
  OPENEDT_ACTOR_ID, OPENEDT_ACTOR_EMAIL, and OPENEDT_ACTOR_NAME set dev-auth headers`)
}

func getenv(key string, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func splitCSV(value string) []string {
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}
