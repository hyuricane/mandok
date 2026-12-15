package compose

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/docker/compose/v2/pkg/api"
)

type ExpectedPSData struct {
	ID         string `json:"ID"`
	Name       string `json:"Name"`
	Service    string `json:"Service"`
	CreatedAt  string `json:"CreatedAt"`
	Image      string `json:"Image"`
	Status     string `json:"Status"`
	State      string `json:"State"`
	Size       string `json:"Size"`
	RunningFor string `json:"RunningFor"`
	ExitCode   int    `json:"ExitCode"`
}

type ExtendedPSData struct {
	ExpectedPSData `json:",inline"`
	ID             string `json:"ID"`
	Labels         string `json:"Labels"`
}

type ServiceStatus struct {
	Name      string            `json:"Name"`
	State     string            `json:"State"`
	Status    string            `json:"Status"`
	Image     string            `json:"Image"`
	Expected  int               `json:"Expected"`
	Running   int               `json:"Running"`
	ExitCode  int               `json:"ExitCode"`
	Routes    []string          `json:"Route,omitempty"`
	Ports     []string          `json:"Ports,omitempty"`
	ImageTags []ImageTagHistory `json:"ImageTags,omitempty"`
}

func GetStatus(projectDir string, services ...string) (map[string]ServiceStatus, error) {
	retval := map[string]ServiceStatus{}

	ctx := context.Background()
	project, err := LoadProject(ctx, projectDir)
	if err != nil {
		return nil, err
	}
	tags, err := ListImageTags(filepath.Join(project.WorkingDir, "tags.env"))
	if err != nil {
		return nil, err
	}
	for k, v := range project.Services {
		ports := []string{}
		if v.Ports != nil {
			for _, port := range v.Ports {
				portsegments := []string{}
				if port.HostIP != "" {
					portsegments = append(portsegments, port.HostIP)
				}
				if port.Target != 0 {
					portsegments = append(portsegments, strconv.Itoa(int(port.Target)))
				}
				if port.Published != "" {
					portsegments = append(portsegments, port.Published)
				}
				if port.Protocol != "" {
					portsegments = append(portsegments, port.Protocol)
				}
				if len(portsegments) > 0 {
					ports = append(ports, strings.Join(portsegments, ":"))
				}
			}
		}
		ss := ServiceStatus{
			Name:      v.Name,
			Image:     v.Image,
			Ports:     ports,
			ImageTags: tags[v.Name],
		}
		if v.Deploy != nil && v.Deploy.Replicas != nil {
			ss.Expected = int(*v.Deploy.Replicas)
		}
		if v.Labels != nil {
			if route, ok := v.Labels["traefik.http.routers."+project.Name+"_"+k+".rule"]; ok {
				re := regexp.MustCompile("Host\\(`(.*?)`\\)")
				routes := []string{}
				for _, match := range re.FindAllStringSubmatch(route, -1) {
					if len(match) == 2 {
						routes = append(routes, match[1])
					}
				}
				ss.Routes = routes
			}
		}
		retval[k] = ss
	}
	psAll := len(services) == 0
	apiClient := getAPI()
	psSummary, err := apiClient.Ps(ctx, project.Name, api.PsOptions{
		Project:  project.Project,
		Services: services,
		All:      psAll,
	})
	if err != nil {
		return nil, err
	}
	for _, ps := range psSummary {
		status, ok := retval[ps.Service]
		if ok {
			status.Image = ps.Image
			status.Status = ps.Status
			status.State = ps.State
			status.ExitCode = ps.ExitCode
			if status.Expected == 0 {
				status.Expected = 1
			}
			if ps.State == "running" {
				status.Running++
			}
			retval[ps.Service] = status
		}
	}

	return retval, nil
}

func GetStatusExt(projectDir string, all bool, services ...string) (map[string]ExtendedPSData, error) {
	project, err := LoadProject(context.Background(), projectDir)
	if err != nil {
		return nil, err
	}

	apiClient := getAPI()
	psSummary, err := apiClient.Ps(context.Background(), project.Name, api.PsOptions{
		Project:  project.Project,
		Services: services,
		All:      all,
	})
	if err != nil {
		return nil, err
	}
	now := time.Now()
	retval := map[string]ExtendedPSData{}
	for _, ps := range psSummary {
		createdAt := time.Unix(ps.Created, 0)

		var runningFor string
		switch ps.State {
		case "running":
			duration := now.Sub(createdAt).Round(time.Second)
			runningFor = fmt.Sprintf("Up %s", formatDurationHuman(duration))
		case "exited", "dead":
			duration := now.Sub(createdAt).Round(time.Second)
			runningFor = fmt.Sprintf("Exited (%d) %s ago", ps.ExitCode, formatDurationHuman(duration))
		default:
			runningFor = ps.Status // fallback to raw status if weird state
		}
		var labels string
		for k, v := range ps.Labels {
			labels += fmt.Sprintf("%s=%s,", k, v)
		}
		retval[ps.Service] = ExtendedPSData{
			ExpectedPSData: ExpectedPSData{
				ID:         ps.ID,
				Name:       ps.Name,
				Service:    ps.Service,
				CreatedAt:  createdAt.Format(time.DateTime),
				Image:      ps.Image,
				Status:     ps.Status,
				State:      ps.State,
				Size:       "0B (not available)",
				RunningFor: runningFor,
				ExitCode:   ps.ExitCode,
			},
			ID:     ps.ID,
			Labels: labels,
		}

	}
	return retval, nil
}

func formatDurationHuman(d time.Duration) string {
	if d < time.Minute {
		return "less than a minute"
	}
	if d < time.Hour {
		mins := int(d.Minutes())
		if mins == 1 {
			return "1 minute"
		}
		return fmt.Sprintf("%d minutes", mins)
	}
	if d < 24*time.Hour {
		hours := int(d.Hours())
		if hours == 1 {
			return "about an hour"
		}
		return fmt.Sprintf("%d hours", hours)
	}
	days := int(d.Hours() / 24)
	if days == 1 {
		return "1 day"
	}
	return fmt.Sprintf("%d days", days)
}
