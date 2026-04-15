package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/squadlogic/squadlogic/internal/core"
	"github.com/squadlogic/squadlogic/internal/security"
)

// APIDiscovery parses Swagger/OpenAPI specs to discover endpoints and generate test cases.
type APIDiscovery struct {
	BaseAgent
}

// NewAPIDiscovery creates a new APIDiscovery agent.
func NewAPIDiscovery(eventBus *core.EventBus, deps *Deps) *APIDiscovery {
	return &APIDiscovery{
		BaseAgent: NewBaseAgent(
			"APIDiscovery",
			"Discovers API endpoints from Swagger/OpenAPI specs and generates test cases with test data",
			[]string{"api_discover", "parse_openapi", "generate_api_tests"},
			eventBus,
			deps,
		),
	}
}

// Execute dispatches to the appropriate discovery action.
func (a *APIDiscovery) Execute(ctx context.Context, job *core.Job) (*core.Result, error) {
	a.setStatus(core.AgentStatusRunning)
	defer a.setStatus(core.AgentStatusIdle)

	action, _ := job.Params["action"].(string)
	switch action {
	case "discover":
		return a.discoverEndpoints(ctx, job)
	case "generate_tests":
		return a.generateAPITests(ctx, job)
	case "generate_lifecycle_suites":
		return a.generateLifecycleSuites(ctx, job)
	default:
		return a.discoverEndpoints(ctx, job)
	}
}

// discoverEndpoints fetches and parses an OpenAPI/Swagger spec.
func (a *APIDiscovery) discoverEndpoints(ctx context.Context, job *core.Job) (*core.Result, error) {
	specURL, _ := job.Params["spec_url"].(string)
	specJSON, _ := job.Params["spec_json"].(string)

	if specURL == "" && specJSON == "" {
		return &core.Result{Status: core.AgentStatusFailed, Error: "spec_url or spec_json parameter is required"}, nil
	}

	a.emitProgress(ctx, 0.1, "Loading OpenAPI specification")

	var specData []byte
	var err error

	if specURL != "" {
		client := security.ProxiedHTTPClient()
		client.Timeout = 20 * time.Second
		req, _ := http.NewRequestWithContext(ctx, "GET", specURL, nil)
		req.Header.Set("Accept", "application/json,application/yaml,*/*")
		resp, reqErr := client.Do(req)
		if reqErr != nil {
			return &core.Result{Status: core.AgentStatusFailed, Error: fmt.Sprintf("Failed to fetch spec: %v", reqErr)}, nil
		}
		specData, err = io.ReadAll(io.LimitReader(resp.Body, 10*1024*1024))
		resp.Body.Close()
		if err != nil {
			return &core.Result{Status: core.AgentStatusFailed, Error: fmt.Sprintf("Failed to read spec: %v", err)}, nil
		}
	} else {
		specData = []byte(specJSON)
	}

	a.emitProgress(ctx, 0.3, "Parsing specification")

	var spec map[string]interface{}
	if err := json.Unmarshal(specData, &spec); err != nil {
		return &core.Result{Status: core.AgentStatusFailed, Error: fmt.Sprintf("Failed to parse spec JSON: %v", err)}, nil
	}

	// Detect spec version
	specVersion := "unknown"
	if v, ok := spec["openapi"].(string); ok {
		specVersion = "OpenAPI " + v
	} else if v, ok := spec["swagger"].(string); ok {
		specVersion = "Swagger " + v
	}

	// Extract info
	title := ""
	description := ""
	baseURL := specURL
	if info, ok := spec["info"].(map[string]interface{}); ok {
		title, _ = info["title"].(string)
		description, _ = info["description"].(string)
	}

	// Try to extract server base URL
	if servers, ok := spec["servers"].([]interface{}); ok && len(servers) > 0 {
		if s, ok := servers[0].(map[string]interface{}); ok {
			if u, ok := s["url"].(string); ok {
				baseURL = u
			}
		}
	} else if host, ok := spec["host"].(string); ok {
		scheme := "https"
		if schemes, ok := spec["schemes"].([]interface{}); ok && len(schemes) > 0 {
			scheme, _ = schemes[0].(string)
		}
		basePath, _ := spec["basePath"].(string)
		baseURL = fmt.Sprintf("%s://%s%s", scheme, host, basePath)
	}

	// Extract schemas for test data generation
	schemas := extractSchemas(spec)

	// Extract security schemes (OpenAPI 3.x + Swagger 2.x)
	securitySchemes := extractSecuritySchemes(spec)

	// Parse paths
	var endpoints []core.DiscoveredEndpoint
	paths, ok := spec["paths"].(map[string]interface{})
	if !ok {
		return &core.Result{Status: core.AgentStatusFailed, Error: "No paths found in spec"}, nil
	}

	a.emitProgress(ctx, 0.5, fmt.Sprintf("Parsing %d paths", len(paths)))

	for path, methods := range paths {
		methodMap, ok := methods.(map[string]interface{})
		if !ok {
			continue
		}
		for method, opData := range methodMap {
			method = strings.ToUpper(method)
			if method == "PARAMETERS" || method == "SERVERS" || method == "$REF" {
				continue
			}
			op, ok := opData.(map[string]interface{})
			if !ok {
				continue
			}

			endpoint := core.DiscoveredEndpoint{
				Path:        path,
				Method:      method,
				OperationID: strVal(op, "operationId"),
				Summary:     strVal(op, "summary"),
				Description: strVal(op, "description"),
			}

			// Tags
			if tags, ok := op["tags"].([]interface{}); ok {
				for _, t := range tags {
					if ts, ok := t.(string); ok {
						endpoint.Tags = append(endpoint.Tags, ts)
					}
				}
			}

			// Parameters
			if params, ok := op["parameters"].([]interface{}); ok {
				for _, p := range params {
					pm, ok := p.(map[string]interface{})
					if !ok {
						continue
					}
					paramIn := strVal(pm, "in")

					// Swagger 2.x: "in": "body" parameter → treat as request body
					if paramIn == "body" {
						if schema, ok := pm["schema"].(map[string]interface{}); ok {
							body := &core.EndpointBody{
								ContentType: "application/json",
								Schema:      schema,
								Example:     generateSampleFromSchema(schema, schemas),
							}
							if req, ok := pm["required"].(bool); ok {
								body.Required = req
							}
							endpoint.RequestBody = body
						}
						continue
					}

					param := core.EndpointParam{
						Name:        strVal(pm, "name"),
						In:          paramIn,
						Description: strVal(pm, "description"),
					}
					if req, ok := pm["required"].(bool); ok {
						param.Required = req
					}
					if schema, ok := pm["schema"].(map[string]interface{}); ok {
						param.Type = strVal(schema, "type")
						param.Format = strVal(schema, "format")
						param.Schema = schema
						param.Example = generateSampleValue(param.Type, param.Format, param.Name)
					} else {
						param.Type = strVal(pm, "type")
						param.Format = strVal(pm, "format")
						param.Example = generateSampleValue(param.Type, param.Format, param.Name)
					}
					endpoint.Parameters = append(endpoint.Parameters, param)
				}
			}

			// Request body (OpenAPI 3.x)
			if reqBody, ok := op["requestBody"].(map[string]interface{}); ok {
				body := &core.EndpointBody{}
				if req, ok := reqBody["required"].(bool); ok {
					body.Required = req
				}
				if content, ok := reqBody["content"].(map[string]interface{}); ok {
					for ct, ctData := range content {
						body.ContentType = ct
						if ctMap, ok := ctData.(map[string]interface{}); ok {
							body.Schema = ctMap["schema"]
							body.Example = generateSampleFromSchema(ctMap["schema"], schemas)
						}
						break // take first content type
					}
				}
				endpoint.RequestBody = body
			}

			// Responses
			if responses, ok := op["responses"].(map[string]interface{}); ok {
				endpoint.Responses = make(map[string]core.EndpointResp)
				for code, respData := range responses {
					resp := core.EndpointResp{}
					if rm, ok := respData.(map[string]interface{}); ok {
						resp.Description = strVal(rm, "description")
						if content, ok := rm["content"].(map[string]interface{}); ok {
							for ct, ctData := range content {
								resp.ContentType = ct
								if ctMap, ok := ctData.(map[string]interface{}); ok {
									resp.Schema = ctMap["schema"]
								}
								break
							}
						}
					}
					endpoint.Responses[code] = resp
				}
			}

			// Security
			if sec, ok := op["security"].([]interface{}); ok {
				for _, s := range sec {
					if sm, ok := s.(map[string]interface{}); ok {
						secItem := make(map[string][]string)
						for k, v := range sm {
							if va, ok := v.([]interface{}); ok {
								scopes := make([]string, 0)
								for _, s := range va {
									if ss, ok := s.(string); ok {
										scopes = append(scopes, ss)
									}
								}
								secItem[k] = scopes
							}
						}
						endpoint.Security = append(endpoint.Security, secItem)
					}
				}
			}

			// Generate test data from request body + params
			endpoint.TestData = generateEndpointTestData(endpoint, schemas)

			endpoints = append(endpoints, endpoint)
		}
	}

	a.emitProgress(ctx, 0.9, fmt.Sprintf("Discovered %d endpoints", len(endpoints)))

	return &core.Result{
		ID:     uuid.New().String(),
		Status: core.AgentStatusSuccess,
		Data: map[string]interface{}{
			"spec_version":     specVersion,
			"title":            title,
			"description":      description,
			"base_url":         baseURL,
			"endpoint_count":   len(endpoints),
			"endpoints":        endpoints,
			"security_schemes": securitySchemes,
		},
	}, nil
}

// generateAPITests creates test cases from discovered endpoints.
func (a *APIDiscovery) generateAPITests(ctx context.Context, job *core.Job) (*core.Result, error) {
	endpointsRaw, _ := job.Params["endpoints"].([]interface{})
	baseURL, _ := job.Params["base_url"].(string)

	if len(endpointsRaw) == 0 {
		return &core.Result{Status: core.AgentStatusFailed, Error: "endpoints parameter is required"}, nil
	}

	a.emitProgress(ctx, 0.2, "Generating API test cases")

	var testCases []core.TestCase
	for _, er := range endpointsRaw {
		em, ok := er.(map[string]interface{})
		if !ok {
			continue
		}
		path := strVal(em, "path")
		method := strVal(em, "method")
		summary := strVal(em, "summary")
		opID := strVal(em, "operation_id")

		testName := opID
		if testName == "" {
			testName = fmt.Sprintf("%s %s", method, path)
		}

		fullURL := baseURL + path

		// 1) Happy path test
		testCases = append(testCases, core.TestCase{
			ID:          uuid.New().String(),
			Title:       fmt.Sprintf("API: %s - Happy Path", testName),
			Description: fmt.Sprintf("%s %s: %s", method, path, summary),
			Category:    "api",
			Tags:        []string{"api", "happy_path", "discovery"},
			Steps: []core.TestStep{
				{Order: 1, Action: fmt.Sprintf("Send %s request to %s with valid params", method, fullURL), Expected: "Response status 2xx", AgentName: "APIProbe"},
				{Order: 2, Action: "Validate response body matches schema", Expected: "Response body is valid JSON", AgentName: "APIProbe"},
			},
		})

		// 2) Error handling test (for POST/PUT/PATCH)
		if method == "POST" || method == "PUT" || method == "PATCH" {
			testCases = append(testCases, core.TestCase{
				ID:          uuid.New().String(),
				Title:       fmt.Sprintf("API: %s - Invalid Input", testName),
				Description: fmt.Sprintf("%s %s with invalid/missing required fields", method, path),
				Category:    "api",
				Tags:        []string{"api", "error_handling", "discovery"},
				Steps: []core.TestStep{
					{Order: 1, Action: fmt.Sprintf("Send %s request to %s with empty body", method, fullURL), Expected: "Response status 400 or 422", AgentName: "APIProbe"},
				},
			})
		}

		// 3) Auth test (if endpoint has security)
		if secRaw, ok := em["security"].([]interface{}); ok && len(secRaw) > 0 {
			testCases = append(testCases, core.TestCase{
				ID:          uuid.New().String(),
				Title:       fmt.Sprintf("API: %s - Unauthorized", testName),
				Description: fmt.Sprintf("%s %s without authentication", method, path),
				Category:    "api",
				Tags:        []string{"api", "auth", "security", "discovery"},
				Steps: []core.TestStep{
					{Order: 1, Action: fmt.Sprintf("Send %s request to %s without auth header", method, fullURL), Expected: "Response status 401 or 403", AgentName: "APIProbe"},
				},
			})
		}

		// 4) Not Found test (for endpoints with path params)
		if strings.Contains(path, "{") {
			testCases = append(testCases, core.TestCase{
				ID:          uuid.New().String(),
				Title:       fmt.Sprintf("API: %s - Not Found", testName),
				Description: fmt.Sprintf("%s %s with non-existent ID", method, path),
				Category:    "api",
				Tags:        []string{"api", "error_handling", "discovery"},
				Steps: []core.TestStep{
					{Order: 1, Action: fmt.Sprintf("Send %s request to %s with non-existent path param", method, fullURL), Expected: "Response status 404", AgentName: "APIProbe"},
				},
			})
		}
	}

	a.emitProgress(ctx, 0.9, fmt.Sprintf("Generated %d API test cases", len(testCases)))

	return &core.Result{
		ID:     uuid.New().String(),
		Status: core.AgentStatusSuccess,
		Data: map[string]interface{}{
			"test_case_count": len(testCases),
			"test_cases":      testCases,
		},
	}, nil
}

// ── Schema & test data generation helpers ──

func extractSchemas(spec map[string]interface{}) map[string]interface{} {
	schemas := make(map[string]interface{})

	// OpenAPI 3.x: components.schemas
	if components, ok := spec["components"].(map[string]interface{}); ok {
		if s, ok := components["schemas"].(map[string]interface{}); ok {
			for k, v := range s {
				schemas[k] = v
			}
		}
	}
	// Swagger 2.x: definitions
	if defs, ok := spec["definitions"].(map[string]interface{}); ok {
		for k, v := range defs {
			schemas[k] = v
		}
	}
	return schemas
}

// extractSecuritySchemes extracts security scheme definitions from the spec.
// Returns a list of {name, type, scheme, in, description} maps.
func extractSecuritySchemes(spec map[string]interface{}) []map[string]string {
	var schemes []map[string]string

	// OpenAPI 3.x: components.securitySchemes
	if components, ok := spec["components"].(map[string]interface{}); ok {
		if ss, ok := components["securitySchemes"].(map[string]interface{}); ok {
			for name, def := range ss {
				if dm, ok := def.(map[string]interface{}); ok {
					scheme := map[string]string{
						"name":        name,
						"type":        strVal(dm, "type"),
						"scheme":      strVal(dm, "scheme"),
						"in":          strVal(dm, "in"),
						"description": strVal(dm, "description"),
					}
					if bf, ok := dm["bearerFormat"].(string); ok {
						scheme["bearer_format"] = bf
					}
					schemes = append(schemes, scheme)
				}
			}
		}
	}

	// Swagger 2.x: securityDefinitions
	if sd, ok := spec["securityDefinitions"].(map[string]interface{}); ok {
		for name, def := range sd {
			if dm, ok := def.(map[string]interface{}); ok {
				schemeType := strVal(dm, "type")
				scheme := map[string]string{
					"name":        name,
					"type":        schemeType,
					"description": strVal(dm, "description"),
					"in":          strVal(dm, "in"),
				}
				// Swagger 2 type mapping
				switch schemeType {
				case "apiKey":
					scheme["param_name"] = strVal(dm, "name")
				case "oauth2":
					scheme["flow"] = strVal(dm, "flow")
				case "basic":
					scheme["scheme"] = "basic"
				}
				schemes = append(schemes, scheme)
			}
		}
	}

	return schemes
}

func generateSampleValue(typeName, format, fieldName string) interface{} {
	fn := strings.ToLower(fieldName)
	// Smart field-name-based generation
	switch {
	case strings.Contains(fn, "email"):
		return "test@example.com"
	case strings.Contains(fn, "name") && strings.Contains(fn, "first"):
		return "John"
	case strings.Contains(fn, "name") && strings.Contains(fn, "last"):
		return "Doe"
	case strings.Contains(fn, "name"):
		return "Test User"
	case strings.Contains(fn, "phone"):
		return "+1-555-0100"
	case strings.Contains(fn, "url") || strings.Contains(fn, "uri"):
		return "https://example.com"
	case strings.Contains(fn, "password"):
		return "TestPass123!"
	case strings.Contains(fn, "date"):
		return time.Now().Format("2006-01-02")
	case strings.Contains(fn, "id"):
		return uuid.New().String()[:8]
	case strings.Contains(fn, "description") || strings.Contains(fn, "comment"):
		return "Test description"
	case strings.Contains(fn, "title") || strings.Contains(fn, "subject"):
		return "Test Title"
	case strings.Contains(fn, "address"):
		return "123 Test Street"
	case strings.Contains(fn, "city"):
		return "TestCity"
	case strings.Contains(fn, "country"):
		return "US"
	case strings.Contains(fn, "zip") || strings.Contains(fn, "postal"):
		return "12345"
	}

	// Type-based fallback
	switch typeName {
	case "string":
		switch format {
		case "date":
			return time.Now().Format("2006-01-02")
		case "date-time":
			return time.Now().Format(time.RFC3339)
		case "email":
			return "test@example.com"
		case "uri", "url":
			return "https://example.com"
		case "uuid":
			return uuid.New().String()
		default:
			return "test_string"
		}
	case "integer", "int32", "int64":
		return rand.Intn(1000) + 1
	case "number", "float", "double":
		return 99.99
	case "boolean":
		return true
	case "array":
		return []interface{}{}
	default:
		return "test_value"
	}
}

func generateSampleFromSchema(schema interface{}, allSchemas map[string]interface{}) interface{} {
	if schema == nil {
		return nil
	}
	s, ok := schema.(map[string]interface{})
	if !ok {
		return nil
	}

	// Follow $ref
	if ref, ok := s["$ref"].(string); ok {
		parts := strings.Split(ref, "/")
		refName := parts[len(parts)-1]
		if resolved, ok := allSchemas[refName]; ok {
			return generateSampleFromSchema(resolved, allSchemas)
		}
		return nil
	}

	typeName := strVal(s, "type")

	switch typeName {
	case "object":
		obj := make(map[string]interface{})
		if props, ok := s["properties"].(map[string]interface{}); ok {
			for name, propSchema := range props {
				if propMap, ok := propSchema.(map[string]interface{}); ok {
					propType := strVal(propMap, "type")
					propFormat := strVal(propMap, "format")
					if propType == "object" || propType == "array" {
						obj[name] = generateSampleFromSchema(propSchema, allSchemas)
					} else if ref, ok := propMap["$ref"].(string); ok {
						parts := strings.Split(ref, "/")
						refName := parts[len(parts)-1]
						if resolved, ok := allSchemas[refName]; ok {
							obj[name] = generateSampleFromSchema(resolved, allSchemas)
						}
					} else {
						obj[name] = generateSampleValue(propType, propFormat, name)
					}
				}
			}
		}
		return obj
	case "array":
		if items, ok := s["items"]; ok {
			sample := generateSampleFromSchema(items, allSchemas)
			if sample != nil {
				return []interface{}{sample}
			}
		}
		return []interface{}{}
	default:
		format := strVal(s, "format")
		return generateSampleValue(typeName, format, "")
	}
}

func generateEndpointTestData(endpoint core.DiscoveredEndpoint, schemas map[string]interface{}) map[string]interface{} {
	data := make(map[string]interface{})

	// Path params
	pathParams := make(map[string]interface{})
	queryParams := make(map[string]interface{})
	headerParams := make(map[string]interface{})
	for _, p := range endpoint.Parameters {
		val := p.Example
		if val == nil {
			val = generateSampleValue(p.Type, p.Format, p.Name)
		}
		switch p.In {
		case "path":
			pathParams[p.Name] = val
		case "query":
			queryParams[p.Name] = val
		case "header":
			headerParams[p.Name] = val
		}
	}
	if len(pathParams) > 0 {
		data["path_params"] = pathParams
	}
	if len(queryParams) > 0 {
		data["query_params"] = queryParams
	}
	if len(headerParams) > 0 {
		data["headers"] = headerParams
	}

	// Request body
	if endpoint.RequestBody != nil && endpoint.RequestBody.Schema != nil {
		bodyData := generateSampleFromSchema(endpoint.RequestBody.Schema, schemas)
		if bodyData != nil {
			data["body"] = bodyData
		}
	}

	return data
}

// extractStepDetails extracts headers (from header-type params) and query params from endpoint parameters.
func extractStepDetails(params []interface{}) (headers map[string]string, queryParams map[string]string, caseParams []map[string]interface{}) {
	headers = map[string]string{}
	queryParams = map[string]string{}
	for _, p := range params {
		pm, ok := p.(map[string]interface{})
		if !ok {
			continue
		}
		name := strVal(pm, "name")
		in := strVal(pm, "in")
		example := pm["example"]
		exStr := ""
		if example != nil {
			exStr = fmt.Sprintf("%v", example)
		}
		// Flatten to case-level parameter info
		cp := map[string]interface{}{
			"name":     name,
			"in":       in,
			"required": pm["required"],
			"type":     strVal(pm, "type"),
		}
		if desc := strVal(pm, "description"); desc != "" {
			cp["description"] = desc
		}
		if example != nil {
			cp["example"] = example
		}
		caseParams = append(caseParams, cp)

		switch in {
		case "header":
			if exStr != "" {
				headers[name] = exStr
			}
		case "query":
			if exStr != "" {
				queryParams[name] = exStr
			}
		}
	}
	return
}

// extractPayload returns the request body example or schema for use as payload.
func extractPayload(rb map[string]interface{}) interface{} {
	if rb == nil {
		return nil
	}
	if ex, ok := rb["example"]; ok && ex != nil {
		return ex
	}
	if schema, ok := rb["schema"]; ok && schema != nil {
		return schema
	}
	return nil
}

// generateLifecycleSuites groups endpoints by resource and creates CRUD lifecycle test suites.
// For each resource that has POST+GET+PUT/PATCH+DELETE, it creates an ordered suite:
// Create → Get → Update → Get → Delete → Get(verify deleted)
func (a *APIDiscovery) generateLifecycleSuites(ctx context.Context, job *core.Job) (*core.Result, error) {
	endpointsRaw, _ := job.Params["endpoints"].([]interface{})
	baseURL, _ := job.Params["base_url"].(string)
	specURL, _ := job.Params["spec_url"].(string)

	if len(endpointsRaw) == 0 {
		return &core.Result{Status: core.AgentStatusFailed, Error: "endpoints parameter is required"}, nil
	}

	// Extract security schemes if provided
	secSchemesRaw, _ := job.Params["security_schemes"].([]interface{})
	authStrategy := ""
	authHeader := ""
	authHeaderValue := ""
	for _, ss := range secSchemesRaw {
		sm, ok := ss.(map[string]interface{})
		if !ok {
			continue
		}
		schemeType := strVal(sm, "type")
		scheme := strVal(sm, "scheme")
		switch {
		case schemeType == "http" && scheme == "bearer", schemeType == "oauth2":
			authStrategy = "bearer"
			authHeader = "Authorization"
			bf := strVal(sm, "bearer_format")
			if bf != "" {
				authHeaderValue = fmt.Sprintf("Bearer <your_%s_token>", strings.ToLower(bf))
			} else {
				authHeaderValue = "Bearer <your_token>"
			}
		case schemeType == "http" && scheme == "basic", schemeType == "basic":
			authStrategy = "basic"
			authHeader = "Authorization"
			authHeaderValue = "Basic <base64(username:password)>"
		case schemeType == "apiKey":
			authStrategy = "apikey"
			authHeader = strVal(sm, "param_name")
			if authHeader == "" {
				authHeader = strVal(sm, "name")
			}
			authHeaderValue = "<your_api_key>"
		}
		if authStrategy != "" {
			break // use first recognized scheme
		}
	}

	a.emitProgress(ctx, 0.1, "Analyzing endpoints for lifecycle patterns")

	// Group endpoints by resource path (strip {id} suffix)
	type endpointInfo struct {
		Path        string
		Method      string
		OpID        string
		Summary     string
		TestData    map[string]interface{}
		Parameters  []interface{}
		RequestBody map[string]interface{}
	}
	resources := map[string][]endpointInfo{}

	for _, er := range endpointsRaw {
		em, ok := er.(map[string]interface{})
		if !ok {
			continue
		}
		path := strVal(em, "path")
		method := strings.ToUpper(strVal(em, "method"))

		// Derive resource name by stripping trailing /{id} or /{param}
		resKey := path
		if idx := strings.LastIndex(path, "/{" ); idx > 0 {
			resKey = path[:idx]
		}

		td, _ := em["test_data"].(map[string]interface{})
		params, _ := em["parameters"].([]interface{})
		rb, _ := em["request_body"].(map[string]interface{})

		resources[resKey] = append(resources[resKey], endpointInfo{
			Path:        path,
			Method:      method,
			OpID:        strVal(em, "operation_id"),
			Summary:     strVal(em, "summary"),
			TestData:    td,
			Parameters:  params,
			RequestBody: rb,
		})
	}

	a.emitProgress(ctx, 0.4, fmt.Sprintf("Found %d resource groups", len(resources)))

	// Helper to inject auth header into step headers
	injectAuth := func(headers map[string]string) map[string]string {
		if authHeader != "" && authHeaderValue != "" {
			headers[authHeader] = authHeaderValue
		}
		return headers
	}

	// Build suite-level auth from security schemes
	var suiteAuth *core.TestAuth
	if authStrategy != "" {
		suiteAuth = &core.TestAuth{
			Strategy:       authStrategy,
			TokenInjection: "header",
		}
	}

	var suites []core.TestSuite
	now := time.Now().Format(time.RFC3339)

	for resPath, eps := range resources {
		// Index methods available
		methodMap := map[string]endpointInfo{}
		for _, ep := range eps {
			methodMap[ep.Method] = ep
		}

		// Check for lifecycle pattern: need at least POST + GET + DELETE
		_, hasPost := methodMap["POST"]
		_, hasGet := methodMap["GET"]
		_, hasDelete := methodMap["DELETE"]
		_, hasPut := methodMap["PUT"]
		_, hasPatch := methodMap["PATCH"]

		resName := resPath
		if idx := strings.LastIndex(resPath, "/"); idx >= 0 {
			resName = resPath[idx+1:]
		}
		resName = strings.Title(strings.TrimPrefix(resName, "/"))

		if hasPost && hasGet && hasDelete {
			// Full lifecycle suite
			suite := core.TestSuite{
				ID:          uuid.New().String(),
				Name:        fmt.Sprintf("%s Lifecycle (CRUD)", resName),
				Description: fmt.Sprintf("Full lifecycle test: Create → Get → Update → Get → Delete for %s", resPath),
				Category:    "api_lifecycle",
				Source:      "openapi",
				Tags:        []string{"lifecycle", "crud", "api", "generated"},
				BaseURL:     baseURL,
				SpecURL:     specURL,
				Auth:        suiteAuth,
				CreatedAt:   now,
				UpdatedAt:   now,
				Status:      "ready",
			}

			order := 1
			postEp := methodMap["POST"]
			getEp := methodMap["GET"]

			// Step 1: Create
			postHeaders, postQuery, postParams := extractStepDetails(postEp.Parameters)
			postHeaders["Content-Type"] = "application/json"
			injectAuth(postHeaders)
			postPayload := extractPayload(postEp.RequestBody)
			if postPayload == nil && postEp.TestData != nil {
				postPayload = postEp.TestData
			}
			createURL := fmt.Sprintf("%s%s", baseURL, postEp.Path)
			suite.Cases = append(suite.Cases, core.TestCase{
				ID:          uuid.New().String(),
				Title:       fmt.Sprintf("Create %s", resName),
				Category:    "api",
				Tags:        []string{"create", "lifecycle"},
				Parameters:  postParams,
				RequestBody: postPayload,
				Steps: []core.TestStep{{
					Order:       order,
					Action:      fmt.Sprintf("POST %s with valid body", createURL),
					Expected:    "Status 201 or 200, response contains created resource ID",
					AgentName:   "APIProbe",
					Method:      "POST",
					URL:         createURL,
					Headers:     postHeaders,
					Payload:     postPayload,
					QueryParams: postQuery,
				}},
			})
			order++

			// Step 2: Get (verify created)
			getHeaders, getQuery, getParams := extractStepDetails(getEp.Parameters)
			injectAuth(getHeaders)
			getURL := fmt.Sprintf("%s%s/{id}", baseURL, getEp.Path)
			suite.Cases = append(suite.Cases, core.TestCase{
				ID:         uuid.New().String(),
				Title:      fmt.Sprintf("Get %s (verify created)", resName),
				Category:   "api",
				Tags:       []string{"read", "lifecycle"},
				Parameters: getParams,
				Steps: []core.TestStep{{
					Order:       order,
					Action:      fmt.Sprintf("GET %s using ID from create response", getURL),
					Expected:    "Status 200, response matches created resource",
					AgentName:   "APIProbe",
					Method:      "GET",
					URL:         getURL,
					Headers:     getHeaders,
					QueryParams: getQuery,
				}},
			})
			order++

			// Step 3: Update (PUT or PATCH)
			if hasPut || hasPatch {
				updateMethod := "PUT"
				updateEp := methodMap["PUT"]
				if !hasPut {
					updateMethod = "PATCH"
					updateEp = methodMap["PATCH"]
				}
				updateHeaders, updateQuery, updateParams := extractStepDetails(updateEp.Parameters)
				updateHeaders["Content-Type"] = "application/json"
				injectAuth(updateHeaders)
				updatePayload := extractPayload(updateEp.RequestBody)
				if updatePayload == nil && updateEp.TestData != nil {
					updatePayload = updateEp.TestData
				}
				updateURL := fmt.Sprintf("%s%s/{id}", baseURL, updateEp.Path)
				suite.Cases = append(suite.Cases, core.TestCase{
					ID:          uuid.New().String(),
					Title:       fmt.Sprintf("Update %s", resName),
					Category:    "api",
					Tags:        []string{"update", "lifecycle"},
					Parameters:  updateParams,
					RequestBody: updatePayload,
					Steps: []core.TestStep{{
						Order:       order,
						Action:      fmt.Sprintf("%s %s with modified fields", updateMethod, updateURL),
						Expected:    "Status 200, response reflects updated fields",
						AgentName:   "APIProbe",
						Method:      updateMethod,
						URL:         updateURL,
						Headers:     updateHeaders,
						Payload:     updatePayload,
						QueryParams: updateQuery,
					}},
				})
				order++

				// Step 4: Get (verify updated)
				suite.Cases = append(suite.Cases, core.TestCase{
					ID:         uuid.New().String(),
					Title:      fmt.Sprintf("Get %s (verify updated)", resName),
					Category:   "api",
					Tags:       []string{"read", "lifecycle"},
					Parameters: getParams,
					Steps: []core.TestStep{{
						Order:       order,
						Action:      fmt.Sprintf("GET %s and verify updates persisted", getURL),
						Expected:    "Status 200, response contains updated values",
						AgentName:   "APIProbe",
						Method:      "GET",
						URL:         getURL,
						Headers:     getHeaders,
						QueryParams: getQuery,
					}},
				})
				order++
			}

			// Step 5: Delete
			deleteEp := methodMap["DELETE"]
			deleteHeaders, deleteQuery, deleteParams := extractStepDetails(deleteEp.Parameters)
			injectAuth(deleteHeaders)
			deleteURL := fmt.Sprintf("%s%s/{id}", baseURL, deleteEp.Path)
			suite.Cases = append(suite.Cases, core.TestCase{
				ID:         uuid.New().String(),
				Title:      fmt.Sprintf("Delete %s", resName),
				Category:   "api",
				Tags:       []string{"delete", "lifecycle"},
				Parameters: deleteParams,
				Steps: []core.TestStep{{
					Order:       order,
					Action:      fmt.Sprintf("DELETE %s", deleteURL),
					Expected:    "Status 200 or 204",
					AgentName:   "APIProbe",
					Method:      "DELETE",
					URL:         deleteURL,
					Headers:     deleteHeaders,
					QueryParams: deleteQuery,
				}},
			})
			order++

			// Step 6: Get (verify deleted)
			suite.Cases = append(suite.Cases, core.TestCase{
				ID:         uuid.New().String(),
				Title:      fmt.Sprintf("Get %s (verify deleted)", resName),
				Category:   "api",
				Tags:       []string{"read", "lifecycle", "cleanup_verify"},
				Parameters: getParams,
				Steps: []core.TestStep{{
					Order:       order,
					Action:      fmt.Sprintf("GET %s expecting not found", getURL),
					Expected:    "Status 404, resource no longer exists",
					AgentName:   "APIProbe",
					Method:      "GET",
					URL:         getURL,
					Headers:     getHeaders,
					QueryParams: getQuery,
				}},
			})

			suites = append(suites, suite)
		}
	}

	// Consolidate all non-lifecycle endpoints into a single "API Tests" suite
	var miscCases []core.TestCase
	caseOrder := 1
	for resPath, eps := range resources {
		methodMap := map[string]endpointInfo{}
		for _, ep := range eps {
			methodMap[ep.Method] = ep
		}
		_, hasPost := methodMap["POST"]
		_, hasGet := methodMap["GET"]
		_, hasDelete := methodMap["DELETE"]
		// Skip resources that already got a lifecycle suite
		if hasPost && hasGet && hasDelete {
			continue
		}
		if len(eps) == 0 {
			continue
		}
		for _, ep := range eps {
			epHeaders, epQuery, epParams := extractStepDetails(ep.Parameters)
			injectAuth(epHeaders)
			epPayload := extractPayload(ep.RequestBody)
			if epPayload == nil && ep.TestData != nil {
				epPayload = ep.TestData
			}
			if ep.Method == "POST" || ep.Method == "PUT" || ep.Method == "PATCH" {
				epHeaders["Content-Type"] = "application/json"
			}
			epURL := fmt.Sprintf("%s%s", baseURL, ep.Path)
			resName := resPath
			if idx := strings.LastIndex(resPath, "/"); idx >= 0 {
				resName = resPath[idx+1:]
			}
			miscCases = append(miscCases, core.TestCase{
				ID:          uuid.New().String(),
				Title:       fmt.Sprintf("%s %s (%s)", ep.Method, resName, ep.Path),
				Category:    "api",
				Tags:        []string{"api", ep.Method},
				Parameters:  epParams,
				RequestBody: epPayload,
				Steps: []core.TestStep{{
					Order:       caseOrder,
					Action:      fmt.Sprintf("%s %s", ep.Method, epURL),
					Expected:    "Status 2xx",
					AgentName:   "APIProbe",
					Method:      ep.Method,
					URL:         epURL,
					Headers:     epHeaders,
					Payload:     epPayload,
					QueryParams: epQuery,
				}},
			})
			caseOrder++
		}
	}
	if len(miscCases) > 0 {
		suites = append(suites, core.TestSuite{
			ID:          uuid.New().String(),
			Name:        "General API Tests",
			Description: fmt.Sprintf("API tests for %d non-lifecycle endpoints", len(miscCases)),
			Category:    "api",
			Source:      "openapi",
			Tags:        []string{"api", "generated"},
			BaseURL:     baseURL,
			SpecURL:     specURL,
			Auth:        suiteAuth,
			Cases:       miscCases,
			CreatedAt:   now,
			UpdatedAt:   now,
			Status:      "ready",
		})
	}

	a.emitProgress(ctx, 0.9, fmt.Sprintf("Generated %d test suites", len(suites)))

	return &core.Result{
		ID:     uuid.New().String(),
		Status: core.AgentStatusSuccess,
		Data: map[string]interface{}{
			"suite_count": len(suites),
			"suites":      suites,
		},
	}, nil
}
