import { defineWidget, source, useSource, Face, Figure, Picture } from "popcan/widgets"

export const meta = { name: "Weather now", hosts: ["api.open-meteo.com"] }

type Forecast = { temp: number; code: number; hours: number[] }

export const forecast = source({ every: "30m", retry: "transient" }, async ({ config }): Promise<Forecast> => {
  const r = await fetch(
    `https://api.open-meteo.com/v1/forecast?latitude=${config.lat}&longitude=${config.lon}&current=temperature_2m,weather_code&hourly=temperature_2m&forecast_hours=12`,
  ).then((x) => x.json())
  return { temp: Math.round(r.current.temperature_2m), code: r.current.weather_code, hours: r.hourly.temperature_2m }
})

const sceneOf = (code: number) =>
  code >= 95 ? "storm" : code >= 61 ? "rain" : code >= 45 ? "fog" : code >= 1 ? "cloud" : "sun"

export default defineWidget({
  title: "Weather now",
  sizes: ["s", "m"],
  config: { lat: 52.52, lon: 13.41 },
  render({ size }) {
    const { data, stale } = useSource(forecast)
    if (!data) return <Face layout="scene" big="-" label="Weather" picture={<Picture kind="scene" scene="cloud" />} />
    return (
      <Face
        layout={size === "s" ? "scene" : "split"}
        big={`${data.temp}°`}
        label="Now"
        note={stale ? "Updated earlier" : undefined}
        picture={
          size === "s" ? (
            <Picture kind="scene" scene={sceneOf(data.code)} />
          ) : (
            <Figure kind="curve" label="Next 12 hours" values={data.hours} />
          )
        }
      />
    )
  },
})
