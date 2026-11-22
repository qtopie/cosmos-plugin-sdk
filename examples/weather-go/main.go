package main

import (
	"context"
	"fmt"
	"time"

	"github.com/qtopie/cosmos-plugin-sdk/pluginsdk"
)

type Config struct {
	DefaultCity string `json:"default_city"`
}

type WeatherArgs struct {
	City string `json:"city" desc:"Target city name" default:"Hangzhou"`
	Days int    `json:"days" desc:"Forecast days (1-7)" default:"3"`
}

type WeatherReport struct {
	City        string                `json:"city"`
	CurrentTemp int                   `json:"current_temp"`
	Condition   string                `json:"condition"`
	Days        int                   `json:"days"`
	ReportTime  string                `json:"report_time"`
	UIHint      *pluginsdk.CardUIHint `json:"ui_hint,omitempty"`
}

type WeatherPlugin struct {
	pluginsdk.BasePlugin
	cfg Config
}

func NewWeatherPlugin() *WeatherPlugin {
	return &WeatherPlugin{
		BasePlugin: pluginsdk.NewBase("ext.example.weather", "Weather Example", "0.1.0", pluginsdk.TypeSidecar),
	}
}

func (p *WeatherPlugin) Provision(ctx pluginsdk.Context) error {
	if err := ctx.LoadConfig(&p.cfg); err != nil {
		return err
	}
	if p.cfg.DefaultCity == "" {
		p.cfg.DefaultCity = "Hangzhou"
	}
	ctx.HandleInvoke("get_weather", "Query current weather and forecast", p.GetWeather)
	return nil
}

func (p *WeatherPlugin) GetWeather(_ context.Context, args WeatherArgs) (WeatherReport, error) {
	city := args.City
	if city == "" {
		city = p.cfg.DefaultCity
	}
	days := args.Days
	if days <= 0 || days > 7 {
		days = 3
	}
	return WeatherReport{
		City:        city,
		CurrentTemp: 24,
		Condition:   "Sunny",
		Days:        days,
		ReportTime:  time.Now().Format(time.RFC3339),
		UIHint: &pluginsdk.CardUIHint{
			Template: "metric_weather",
			Title:    fmt.Sprintf("%s Weather", city),
			Actions: []pluginsdk.CardAction{
				{Label: "Refresh", Method: "get_weather", Variant: "primary"},
			},
		},
	}, nil
}

var instance *WeatherPlugin

func init() {
	instance = NewWeatherPlugin()
	_ = instance.Provision(instance.ProvisionContext(nil))
	pluginsdk.MountWASM(instance)
}

func main() {
	pluginsdk.Serve(instance)
}
