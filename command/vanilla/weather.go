package vanilla

import (
	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/commandword"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/game/weather"
)

// BDS 1.26.60's /weather (WeatherCommand: setup, execute): weather
// <clear|rain|thunder> [duration] and weather query, and /toggledownfall. The
// duration is in ticks, 1 to 1000000; without one, 6000 to 17980.

// weatherMaxTime is the longest duration BDS takes.
const weatherMaxTime = 1000000

var weatherSpec = command.Spec{
	Name: commandname.Weather, Permission: command.GameDirectors,
	Overloads: []command.Runnable{weatherSet{}, weatherQuery{}},
}

var toggleDownfall = command.Spec{
	Name: commandname.Toggledownfall, Description: descriptionDownfall, Permission: command.GameDirectors,
	Overloads: []command.Runnable{toggleDownfallRun{}},
}

// weatherSet is /weather <type> [duration].
type weatherSet struct {
	Type     command.Weather
	Duration command.Optional[int32] `cmd:"duration"`
}

// weatherQuery is /weather query.
type weatherQuery struct {
	Query command.Literal `cmd:"query"`
}

// toggleDownfallRun is /toggledownfall.
type toggleDownfallRun struct{}

// worldWeather is the weather of the world the command runs in.
func worldWeather(src command.Source, out *command.Output) *weather.Weather {
	h, ok := player.SourceHost(src)
	if !ok || h.Weather() == nil {
		out.Fail(messagekey.CommandsGenericDimensionNotFound)
		return nil
	}
	return h.Weather()
}

// Run sets the weather: rain and thunder head for on or off, both timers set to the duration.
func (c weatherSet) Run(src command.Source, out *command.Output) {
	w := worldWeather(src, out)
	if w == nil {
		return
	}
	d := w.RandomTime()
	if c.Duration.Set {
		d = c.Duration.Value
	}
	if !inRange(out, d, 1, weatherMaxTime) {
		return
	}
	var rain, thunder float32
	key := messagekey.CommandsWeatherClear
	switch c.Type {
	case commandword.Rain:
		rain, key = 1, messagekey.CommandsWeatherRain
	case commandword.Thunder:
		rain, thunder, key = 1, 1, messagekey.CommandsWeatherThunder
	}
	w.Set(d, d, rain, thunder)
	out.Success(key)
}

// Run says the weather.
func (weatherQuery) Run(src command.Source, out *command.Output) {
	w := worldWeather(src, out)
	if w == nil {
		return
	}
	name := messagekey.CommandsWeatherQueryClear
	switch w.Query() {
	case weather.Raining:
		name = messagekey.CommandsWeatherQueryRain
	case weather.Thundering:
		name = messagekey.CommandsWeatherQueryThunder
	}
	out.Success(messagekey.CommandsWeatherQuery, clientText+name)
}

// Run starts or stops the rain.
func (toggleDownfallRun) Run(src command.Source, out *command.Output) {
	w := worldWeather(src, out)
	if w == nil {
		return
	}
	w.Toggle()
	out.Success(messagekey.CommandsDownfallSuccess)
}
