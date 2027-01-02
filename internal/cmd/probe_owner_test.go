package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/StackEye-IO/stackeye-go-sdk/client"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ownerAPI is a stand-in for the services and devices endpoints. It answers in
// the shape of the real API and records what was asked for.
type ownerAPI struct {
	services []service
	devices  []client.Device
	created  []string // names of the services created
	lists    int      // number of times the services were listed
	deleted  []string // IDs of the services deleted
	fail     bool
	keep     bool // refuse to delete services
}

func (a *ownerAPI) client(t *testing.T) *client.Client {
	t.Helper()
	respond := func(w http.ResponseWriter, status int, data map[string]any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "success", "data": data})
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case a.fail:
			respond(w, http.StatusForbidden, nil)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/services":
			a.lists++
			respond(w, http.StatusOK, map[string]any{"services": a.services})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/services":
			var body struct{ Name string }
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			s := service{ID: uuid.New(), Name: body.Name, ProbeCount: new(int)}
			a.created = append(a.created, s.Name)
			a.services = append([]service{s}, a.services...)
			respond(w, http.StatusCreated, map[string]any{"service": s})
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/v1/services/"):
			if a.keep {
				respond(w, http.StatusForbidden, nil)
				return
			}
			a.deleted = append(a.deleted, strings.TrimPrefix(r.URL.Path, "/v1/services/"))
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/devices":
			respond(w, http.StatusOK, map[string]any{"devices": a.devices})
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	}))
	t.Cleanup(server.Close)
	return newTestClient(t, server)
}

// ownerOf applies the owner to a request and checks that the request names
// exactly one, as the API requires.
func ownerOf(t *testing.T, o probeOwner) uuid.UUID {
	t.Helper()
	req := &client.CreateProbeRequest{}
	o.apply(req)
	require.True(t, (req.DeviceID == nil) != (req.ServiceID == nil), "exactly one owner must be set")
	if req.DeviceID != nil {
		return *req.DeviceID
	}
	return *req.ServiceID
}

func TestResolveProbeOwner_Default(t *testing.T) {
	one := 1
	t.Run("uses a service with the probe's name that has no probes", func(t *testing.T) {
		same := service{ID: uuid.New(), Name: "API", ProbeCount: new(int)}
		a := &ownerAPI{services: []service{{ID: uuid.New(), Name: "API", ProbeCount: &one}, same}}

		o, err := resolveProbeOwner(context.Background(), a.client(t), "", "", "API")
		require.NoError(t, err)
		assert.Equal(t, same.ID, ownerOf(t, o))
		assert.Contains(t, o.note, "unused service")
		assert.Nil(t, o.created)
		assert.Empty(t, a.created)
	})
	t.Run("otherwise creates one", func(t *testing.T) {
		a := &ownerAPI{services: []service{
			{ID: uuid.New(), Name: "API", ProbeCount: &one},      // in use
			{ID: uuid.New(), Name: "API"},                        // may be in use
			{ID: uuid.New(), Name: "api", ProbeCount: new(int)},  // another name
			{ID: uuid.New(), Name: "Shop", ProbeCount: new(int)}, // another name
		}}

		o, err := resolveProbeOwner(context.Background(), a.client(t), "", "", "API")
		require.NoError(t, err)
		assert.Equal(t, []string{"API"}, a.created)
		assert.Equal(t, a.services[0].ID, ownerOf(t, o))
		assert.Contains(t, o.note, "Created service")
		assert.Contains(t, o.note, "--service")
	})
	t.Run("reports a refusal", func(t *testing.T) {
		_, err := resolveProbeOwner(context.Background(), (&ownerAPI{fail: true}).client(t), "", "", "API")
		assert.ErrorContains(t, err, "failed to list services")
	})
}

func TestResolveProbeOwner_Named(t *testing.T) {
	shop, twin1, twin2 := service{ID: uuid.New(), Name: "Shop"}, service{ID: uuid.New(), Name: "Twin"}, service{ID: uuid.New(), Name: "twin"}
	web := client.Device{ID: uuid.New(), Name: "web-01"}
	a := &ownerAPI{services: []service{twin1, twin2, shop}, devices: []client.Device{web}}
	c, id := a.client(t), uuid.New()

	for _, tt := range []struct {
		name, device, service string
		want                  uuid.UUID
		wantErr               string
	}{
		{name: "service by name, ignoring case", service: "shop", want: shop.ID},
		{name: "service by ID", service: id.String(), want: id},
		{name: "device by name", device: "WEB-01", want: web.ID},
		{name: "device by ID", device: id.String(), want: id},
		{name: "unknown service", service: "nope", wantErr: `service "nope" not found`},
		{name: "unknown device", device: "nope", wantErr: `device "nope" not found`},
		{name: "two services with the name", service: "Twin", wantErr: twin2.ID.String()},
	} {
		t.Run(tt.name, func(t *testing.T) {
			o, err := resolveProbeOwner(context.Background(), c, tt.device, tt.service, "API")
			if tt.wantErr != "" {
				assert.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, ownerOf(t, o))
			assert.Empty(t, o.note)
		})
	}
	assert.Empty(t, a.created)
}

func TestProbeOwners_Import(t *testing.T) {
	shop := service{ID: uuid.New(), Name: "Shop", ProbeCount: new(int)}
	spare := service{ID: uuid.New(), Name: "Spare", ProbeCount: new(int)}
	a := &ownerAPI{services: []service{shop, spare}}
	owners := &probeOwners{client: a.client(t)}
	resolve := func(svc, probeName string) (uuid.UUID, string) {
		o, err := owners.resolve(context.Background(), "", svc, probeName)
		require.NoError(t, err)
		return ownerOf(t, o), o.note
	}

	first, firstNote := resolve("", "Twin")
	second, secondNote := resolve("", "Twin")
	assert.NotEqual(t, first, second, "two probes with the same name get a service each")
	assert.Contains(t, firstNote, "--service")
	assert.NotContains(t, secondNote, "--service", "the hint is given once")

	id, _ := resolve("", "Spare")
	assert.Equal(t, spare.ID, id)
	id, _ = resolve("", "Spare")
	assert.NotEqual(t, spare.ID, id, "an unused service is used only once")

	for range 2 {
		id, _ = resolve("shop", "Any")
		assert.Equal(t, shop.ID, id, "a named service can be shared")
	}
	id, _ = resolve("", "Shop")
	assert.NotEqual(t, shop.ID, id, "it is in use now")

	assert.Equal(t, []string{"Twin", "Twin", "Spare", "Shop"}, a.created)
	assert.Equal(t, 1, a.lists)
}

func TestProbeOwner_CleanUp(t *testing.T) {
	refused := fmt.Errorf("failed: %w", &client.APIError{StatusCode: http.StatusForbidden})
	for _, tt := range []struct {
		name        string
		keep        bool
		err         error
		wantDeleted bool
	}{
		{name: "the API refused the probe", err: refused, wantDeleted: true},
		{name: "the key may not delete services", err: refused, keep: true},
		{name: "no answer, so the probe may exist", err: errors.New("timeout")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a, out := &ownerAPI{keep: tt.keep}, &bytes.Buffer{}
			c := a.client(t)
			o, err := resolveProbeOwner(context.Background(), c, "", "", "API")
			require.NoError(t, err)

			ctx, cancel := context.WithCancel(context.Background())
			cancel() // it must work after the command's own time is up
			o.cleanUp(ctx, c, tt.err, out)
			if tt.wantDeleted {
				assert.Equal(t, []string{o.serviceID.String()}, a.deleted)
				assert.Empty(t, out.String())
			} else {
				assert.Empty(t, a.deleted)
				assert.Contains(t, out.String(), o.serviceID.String())
			}
		})
	}
	t.Run("a service that existed before stays", func(t *testing.T) {
		a := &ownerAPI{services: []service{{ID: uuid.New(), Name: "API", ProbeCount: new(int)}}}
		c := a.client(t)
		o, err := resolveProbeOwner(context.Background(), c, "", "", "API")
		require.NoError(t, err)
		o.cleanUp(context.Background(), c, refused, &bytes.Buffer{})
		assert.Empty(t, a.deleted)
	})
}

func TestProbeOwnerChoices(t *testing.T) {
	s, d := service{ID: uuid.New(), Name: "Same"}, client.Device{ID: uuid.New(), Name: "Same"}
	a := &ownerAPI{services: []service{s}, devices: []client.Device{d}}

	choices, err := probeOwnerChoices(context.Background(), a.client(t))
	require.NoError(t, err)
	require.Len(t, choices, 3)
	assert.Empty(t, choices[0].device+choices[0].service)
	assert.Equal(t, s.ID.String(), choices[1].service)
	assert.Equal(t, d.ID.String(), choices[2].device)
	assert.NotEqual(t, choices[1].label, choices[2].label)
}

func TestProbeOwner_BothRefused(t *testing.T) {
	assert.ErrorContains(t, runProbeCreate(context.Background(), &probeCreateFlags{
		name: "API", url: "https://example.com", device: "web-01", service: "Shop",
	}), "either --device or --service")
	assert.ErrorContains(t, runProbeImport(context.Background(), &probeImportFlags{
		file: "x.yaml", device: "web-01", service: "Shop",
	}), "either --device or --service")
	assert.ErrorContains(t, validateProbeConfigs([]probeExportConfig{
		{Name: "API", URL: "https://example.com", CheckType: "http", Device: "web-01", Service: "Shop"},
	}), `probe "API" (index 0): use either device or service`)
}
