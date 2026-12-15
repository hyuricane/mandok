package web

import (
	"io/fs"
	"log"
	"path"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
	"inovasiriset.co.id/docker/manager/conf"
	apiHandlers "inovasiriset.co.id/docker/manager/web/handlers/api/v1"
	"inovasiriset.co.id/docker/manager/web/handlers/dashboard"
	"inovasiriset.co.id/docker/manager/web/middlewares"
	"inovasiriset.co.id/docker/manager/web/templates/layouts"
)

type FallingBackFS struct {
	FSs []fs.FS
}

func (f *FallingBackFS) Open(name string) (fs.File, error) {
	for _, fsys := range f.FSs {
		file, err := fsys.Open(name)
		if err == nil {
			return file, nil
		}
	}
	return nil, fs.ErrNotExist
}
func isHashedStaticAsset(urlPath string) bool {
	base := path.Base(urlPath)
	parts := strings.Split(base, ".")
	if len(parts) < 3 {
		return false
	}
	hash := parts[len(parts)-2]
	if len(hash) < 8 {
		return false
	}
	for _, r := range hash {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

func staticCacheMiddleware(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		if isHashedStaticAsset(c.Request().URL.Path) {
			c.Response().Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		return next(c)
	}
}

func mountStatics(app *echo.Echo, statics map[string][]fs.FS) {
	for prefix, fsys := range statics {
		if len(fsys) == 0 {
			continue
		}
		var staticFS fs.FS
		if len(fsys) == 1 {
			staticFS = fsys[0]
		} else {
			staticFS = &FallingBackFS{FSs: fsys}
		}
		staticGroup := app.Group(prefix, staticCacheMiddleware)
		staticGroup.StaticFS("/", staticFS)
	}
}

func ListenHttp(statics map[string][]fs.FS) error {
	app := echo.New()
	app.HideBanner = true
	app.Pre(middleware.RemoveTrailingSlash())
	app.Use(middleware.Recover())
	app.HTTPErrorHandler = func(err error, c echo.Context) {
		if c.Response().Committed {
			return
		}
		c.Logger().Error(err, c.Path())
		c.Echo().DefaultHTTPErrorHandler(err, c)
	}
	mountStatics(app, statics)
	if staticFsys, ok := statics["/static"]; ok {
		layouts.SetStaticFS(staticFsys...)
	}
	dashboard.RouteDashboard(app.Group(""))

	apiHandlers.RouteDocker(app.Group("/api/docker", middlewares.MiddlewareAuth()))
	apiHandlers.RouteCompose(app.Group("/api/compose", middlewares.MiddlewareAuth()))
	apiHandlers.RouteRepo(app.Group("/api/repo", middlewares.MiddlewareAuth()))

	port := conf.AppConfig.Port
	ip := conf.AppConfig.IP
	log.Println("Starting server on ", ip+":"+port)
	return app.Start(ip + ":" + port)
}
