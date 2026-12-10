package handler_test

import (
	"github.com/artalkjs/artalk/v2/test"
	"github.com/gofiber/fiber/v2"
)

func NewApiTestApp() (*test.TestApp, *fiber.App) {
	app, _ := test.NewTestApp()
	fiberApp := fiber.New(fiber.Config{
		ProxyHeader: "X-Forwarded-For",
		// Match the production default (100MB) so 5MB image samples are accepted.
		BodyLimit: 100 * 1024 * 1024,
	})
	return app, fiberApp
}
