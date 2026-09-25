package compose

import (
	"context"
	"encoding/json"
	"io"
	"time"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/distribution/reference"
	"github.com/docker/compose/v2/pkg/api"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/api/types/registry"
	"github.com/docker/docker/pkg/jsonmessage"
	"github.com/labstack/gommon/log"
)

type ImagePullProgress struct {
	ProjectDir string  `json:"projectDir"`
	Service    string  `json:"service"`
	Image      string  `json:"image"`
	Status     string  `json:"status"`  // "Downloading", "Extracting", "Complete"
	Current    int64   `json:"current"` // Total downloaded bytes across layers
	Total      int64   `json:"total"`   // Total image size across layers
	Percent    float64 `json:"percent"` // 0 - 100%
	Layer      string  `json:"layer"`   // Active layer ID
}

func StartProject(projectDir string, forceRecreate bool, pull bool, services ...string) error {
	ctx := context.Background()
	project, err := LoadProject(ctx, projectDir)
	if err != nil {
		return err
	}

	if len(services) > 0 {
		project.Project, err = project.Project.WithSelectedServices(services)
		if err != nil {
			return err
		}
	}

	recreatePolicy := api.RecreateDiverged
	if forceRecreate {
		recreatePolicy = api.RecreateForce
	}
	for _, service := range services {
		if needPull, _ := ImageNeedPull(ctx, project.Services[service].Image, pull); needPull {
			addImagePullRequest(ImagePullRequest{
				ProjectDir: projectDir,
				Service:    service,
				Image:      project.Services[service].Image,
			})
		}
	}
	addStartProjectRequest(projectDir, api.UpOptions{
		Create: api.CreateOptions{
			Recreate:      recreatePolicy,
			Services:      services,
			RemoveOrphans: true,
			AssumeYes:     true,
			Inherit:       true,
		},
		Start: api.StartOptions{
			Services: services,
			Project:  project.Project,
			Wait:     true,
		},
	})
	return nil
}

func StopProject(projectDir string, service ...string) error {
	ctx := context.Background()
	project, err := LoadProject(ctx, projectDir)
	if err != nil {
		return err
	}
	apiClient := getAPI()
	err = apiClient.Stop(ctx, project.Name, api.StopOptions{
		Project:  project.Project,
		Services: service,
	})
	if err != nil {
		return err
	}
	return nil
}

func DownProject(projectDir string) error {
	ctx := context.Background()
	project, err := LoadProject(ctx, projectDir)
	if err != nil {
		return err
	}
	apiClient := getAPI()
	err = apiClient.Down(ctx, project.Name, api.DownOptions{
		Project: project.Project,
	})
	if err != nil {
		return err
	}
	return nil
}

func ImageNeedPull(ctx context.Context, imageName string, forcePull bool) (bool, error) {
	if forcePull {
		return true, nil
	}
	if imageName == "" {
		return false, nil
	}
	_, err := _dockerClient.ImageInspect(ctx, imageName)
	if err != nil && cerrdefs.IsNotFound(err) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return false, nil
}

func handleImagePullProgress(progress ImagePullProgress) {
	PublishProjectEvent(progress.ProjectDir, DockerComposeEvent{
		Type:    "image",
		Action:  progress.Status,
		Service: progress.Service,
		Time:    time.Now().Format(time.RFC3339),
		ID:      progress.Layer,
		attributes: attributes{
			Name:    progress.Image,
			Current: progress.Current,
			Total:   progress.Total,
			Percent: progress.Percent,
		},
	})
}

func openPullImageStream(ctx context.Context, ref string) (io.ReadCloser, error) {
	// Try without auth first
	reader, err := _dockerClient.ImagePull(ctx, ref, image.PullOptions{})
	if err == nil {
		return reader, nil
	}

	// If err, attempt to authenticate based on registry hostname
	parsedRef, refErr := reference.ParseNamed(ref)
	if refErr != nil {
		log.Printf("[DEBUG] urlErr: %v", refErr)
		return nil, err
	}

	registryHost := reference.Domain(parsedRef)
	if auths := registryAuthsFromEnv(registryHost); len(auths) > 0 {
		for _, auth := range auths {
			registryAuth, encErr := registry.EncodeAuthConfig(auth)
			if encErr != nil {
				continue
			}
			r, pErr := _dockerClient.ImagePull(ctx, ref, image.PullOptions{
				RegistryAuth: registryAuth,
			})
			if pErr == nil {
				return r, nil
			}
		}
	}
	return nil, err
}

func PullImageWithProgress(ctx context.Context, projectDir string, service string, imageName string, progressFunc func(ImagePullProgress)) error {
	reader, err := openPullImageStream(ctx, imageName)
	if err != nil {
		return err
	}
	defer reader.Close()

	if progressFunc == nil {
		_, err = io.Copy(io.Discard, reader)
		return err
	}

	decoder := json.NewDecoder(reader)
	layers := make(map[string]struct{ Current, Total int64 })

	for {
		var jm jsonmessage.JSONMessage
		if err := decoder.Decode(&jm); err != nil {
			if err == io.EOF {
				break
			}
			return err
		}

		if jm.Error != nil {
			return jm.Error
		}

		if jm.ID != "" && jm.Progress != nil {
			layers[jm.ID] = struct{ Current, Total int64 }{
				Current: jm.Progress.Current,
				Total:   jm.Progress.Total,
			}

			var sumCurrent, sumTotal int64
			for _, l := range layers {
				sumCurrent += l.Current
				sumTotal += l.Total
			}

			var percent float64
			if sumTotal > 0 {
				percent = float64(sumCurrent) / float64(sumTotal) * 100.0
			}

			progressFunc(ImagePullProgress{
				ProjectDir: projectDir,
				Service:    service,
				Image:      imageName,
				Status:     jm.Status,
				Current:    sumCurrent,
				Total:      sumTotal,
				Percent:    percent,
				Layer:      jm.ID,
			})
		} else if jm.Status != "" {
			progressFunc(ImagePullProgress{
				ProjectDir: projectDir,
				Service:    service,
				Image:      imageName,
				Status:     jm.Status,
				Layer:      jm.ID,
			})
		}
	}
	return nil
}

func PullImage(ctx context.Context, ref string) error {
	reader, err := openPullImageStream(ctx, ref)
	if err != nil {
		return err
	}
	defer reader.Close()
	_, err = io.Copy(io.Discard, reader)
	return err
}

