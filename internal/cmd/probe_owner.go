package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/StackEye-IO/stackeye-go-sdk/client"
	"github.com/google/uuid"
)

// Every probe belongs to exactly one device or one service, and the API refuses
// a create request without one (probe_owner_required). A user may name either.
// Without one, the probe gets a service of its own, named after it. A service
// that has probes already is never picked: outage alerts are grouped by service,
// so a probe that joined it unnoticed might go down without a message.

const probeOwnerDefault = "a new service named after the probe"

// serviceCleanUpTimeout limits the deletion of a service that is not needed.
const serviceCleanUpTimeout = 10 * time.Second

const (
	probeDeviceHelp  = "device the probe belongs to (name or ID)"
	probeServiceHelp = "service the probe belongs to (name or ID; default: " + probeOwnerDefault + ")"
)

// probeOwner is the device or service of a new probe.
type probeOwner struct {
	deviceID  *uuid.UUID
	serviceID *uuid.UUID
	// note tells the user which service was created or found for them. It is empty
	// if they named the owner themselves.
	note string
	// created is the service that was created for the probe, if any.
	created *service
}

// apply sets the owner on a create request.
func (o probeOwner) apply(req *client.CreateProbeRequest) {
	req.DeviceID, req.ServiceID = o.deviceID, o.serviceID
}

// printNote writes the note, if there is one.
func (o probeOwner) printNote(w io.Writer) {
	if o.note != "" {
		_, _ = fmt.Fprintln(w, o.note)
	}
}

// service is the part of an API service that the commands need.
type service struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	// ProbeCount is only present in the list of services.
	ProbeCount *int `json:"probe_count"`
}

// checkProbeOwner refuses a probe that names both a device and a service.
func checkProbeOwner(deviceLabel, device, serviceLabel, svc string) error {
	if device != "" && svc != "" {
		return fmt.Errorf("use either %s or %s, not both: a probe belongs to one device or one service", deviceLabel, serviceLabel)
	}
	return nil
}

// probeOwnerText is the owner as shown before the API has been asked.
func probeOwnerText(device, svc string) string {
	switch {
	case device != "":
		return "device " + device
	case svc != "":
		return "service " + svc
	default:
		return probeOwnerDefault
	}
}

// resolveProbeOwner finds the owner of a single probe. See probeOwners.resolve.
func resolveProbeOwner(ctx context.Context, c *client.Client, device, svc, probeName string) (probeOwner, error) {
	return (&probeOwners{client: c}).resolve(ctx, device, svc, probeName)
}

// probeOwners finds the owners of one or more probes. It asks for the services
// and for each named device only once, which matters for a long import.
type probeOwners struct {
	client   *client.Client
	services []service // newest first
	listed   bool
	devices  map[string]uuid.UUID
	hinted   bool // the hint about --service was given
}

// resolve finds the device or service with the given name or ID. If both are
// empty it creates a service with the probe's name. If there is one without
// probes already, for example from an earlier attempt, it uses that.
func (o *probeOwners) resolve(ctx context.Context, device, svc, probeName string) (probeOwner, error) {
	if device != "" {
		id, ok := o.devices[device]
		if !ok {
			var err error
			if id, err = ResolveDeviceID(ctx, o.client, device); err != nil {
				return probeOwner{}, err
			}
			if o.devices == nil {
				o.devices = map[string]uuid.UUID{}
			}
			o.devices[device] = id
		}
		return probeOwner{deviceID: &id}, nil
	}
	if id, err := uuid.Parse(svc); err == nil {
		o.setProbeCount(id, 1)
		return probeOwner{serviceID: &id}, nil
	}

	if !o.listed {
		services, err := listServices(ctx, o.client)
		if err != nil {
			return probeOwner{}, err
		}
		o.services, o.listed = services, true
	}
	if svc != "" {
		id, err := findService(o.services, svc)
		if err != nil {
			return probeOwner{}, err
		}
		o.setProbeCount(id, 1)
		return probeOwner{serviceID: &id}, nil
	}

	for _, s := range o.services {
		if s.Name == probeName && s.ProbeCount != nil && *s.ProbeCount == 0 {
			o.setProbeCount(s.ID, 1)
			return probeOwner{serviceID: &s.ID, note: fmt.Sprintf("Using your unused service %q (%s).", s.Name, s.ID)}, nil
		}
	}
	s, err := createService(ctx, o.client, probeName)
	if err != nil {
		return probeOwner{}, err
	}
	note := fmt.Sprintf("Created service %q (%s) for the probe.", s.Name, s.ID)
	if !o.hinted {
		note += " To let probes share a service, name it with --service."
		o.hinted = true
	}
	return probeOwner{serviceID: &s.ID, created: &s, note: note}, nil
}

// setProbeCount records that a listed service has probes now, so that a later
// probe of the same import doesn't take it for an unused one.
func (o *probeOwners) setProbeCount(id uuid.UUID, count int) {
	for i := range o.services {
		if o.services[i].ID == id {
			o.services[i].ProbeCount = &count
		}
	}
}

// cleanUp deletes the service that was created for a probe, after the API
// refused the probe. Without an answer from the API the probe may exist, so the
// service stays. The API itself never deletes a service that has probes.
func (o probeOwner) cleanUp(ctx context.Context, c *client.Client, probeErr error, w io.Writer) {
	if o.created == nil {
		return
	}
	var apiErr *client.APIError
	if errors.As(probeErr, &apiErr) {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), serviceCleanUpTimeout)
		defer cancel()
		if c.Delete(ctx, "/v1/services/"+o.created.ID.String(), nil) == nil {
			return
		}
	}
	_, _ = fmt.Fprintf(w, "Service %q (%s) was created for the probe and may be unused now. The next attempt uses it if it has no probes.\n", o.created.Name, o.created.ID)
}

func createService(ctx context.Context, c *client.Client, name string) (service, error) {
	var response struct {
		Data struct {
			Service service `json:"service"`
		} `json:"data"`
	}
	if err := c.Post(ctx, "/v1/services", map[string]string{"name": name}, &response); err != nil {
		return service{}, fmt.Errorf("failed to create a service for the probe: %w", err)
	}
	return response.Data.Service, nil
}

// listServices returns the organization's services, newest first.
func listServices(ctx context.Context, c *client.Client) ([]service, error) {
	var response struct {
		Data struct {
			Services []service `json:"services"`
		} `json:"data"`
	}
	if err := c.Get(ctx, "/v1/services", &response); err != nil {
		return nil, fmt.Errorf("failed to list services: %w", err)
	}
	return response.Data.Services, nil
}

// findService returns the ID of the one service with this name, ignoring case.
func findService(services []service, name string) (uuid.UUID, error) {
	var matches []service
	for _, s := range services {
		if strings.EqualFold(s.Name, name) {
			matches = append(matches, s)
		}
	}
	switch len(matches) {
	case 0:
		return uuid.Nil, fmt.Errorf("service %q not found", name)
	case 1:
		return matches[0].ID, nil
	}
	ids := make([]string, len(matches))
	for i, s := range matches {
		ids[i] = s.ID.String()
	}
	return uuid.Nil, fmt.Errorf("%d services are named %q; use one of these IDs: %s", len(matches), name, strings.Join(ids, ", "))
}

// probeOwnerChoice is an answer to the wizard's question about the owner. At
// most one of device and service is set; both hold an ID.
type probeOwnerChoice struct {
	label   string
	device  string
	service string
}

// probeOwnerChoices lists the answers for the wizard. The first is the default.
func probeOwnerChoices(ctx context.Context, c *client.Client) ([]probeOwnerChoice, error) {
	services, err := listServices(ctx, c)
	if err != nil {
		return nil, err
	}
	devices, err := client.ListDevices(ctx, c)
	if err != nil {
		return nil, fmt.Errorf("failed to list devices: %w", err)
	}

	choices := []probeOwnerChoice{{label: "Default (" + probeOwnerDefault + ")"}}
	for _, s := range services {
		// Names aren't unique, so the ID is part of the label.
		choices = append(choices, probeOwnerChoice{label: fmt.Sprintf("Service: %s (%s)", s.Name, s.ID), service: s.ID.String()})
	}
	for _, d := range devices {
		choices = append(choices, probeOwnerChoice{label: fmt.Sprintf("Device: %s (%s)", d.Name, d.ID), device: d.ID.String()})
	}
	return choices, nil
}
