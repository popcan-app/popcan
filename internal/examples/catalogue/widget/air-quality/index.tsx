import { defineWidget, source, useSource, Face, Figure } from "popcan/widgets"

export const meta = { name: "Air quality", hosts: ["air-quality-api.open-meteo.com"] }

export const air = source({ every: "hourly", retry: "transient" }, async ({ config }) => {
  const r = await fetch(
    `https://air-quality-api.open-meteo.com/v1/air-quality?latitude=${config.lat}&longitude=${config.lon}&current=european_aqi,pm2_5`,
  ).then((x) => x.json())
  return { aqi: Math.round(r.current.european_aqi), pm25: Number(r.current.pm2_5) }
})

const levelOf = (aqi: number) =>
  aqi <= 20 ? "Good" : aqi <= 40 ? "Fair" : aqi <= 60 ? "Moderate" : aqi <= 80 ? "Poor" : "Very poor"

export default defineWidget({
  title: "Air quality",
  sizes: ["s", "m"],
  config: { lat: 48.85, lon: 2.35 },
  render({ size }) {
    const { data, stale } = useSource(air)
    if (!data) return <Face big="-" label="Air quality" picture={{ icon: "ms:air" }} />
    return (
      <Face
        layout={size === "s" ? "plain" : "split"}
        palette={data.aqi <= 40 ? "mint" : data.aqi <= 60 ? "sand" : "rust"}
        big={String(data.aqi)}
        label={levelOf(data.aqi)}
        detail={size === "m" ? `PM2.5 ${data.pm25.toFixed(1)} µg/m³` : undefined}
        note={stale ? "Updated earlier" : undefined}
      >
        {size === "m" && (
          <Figure kind="gauge" label="European air quality index" value={Math.min(data.aqi, 100)} max={100} />
        )}
      </Face>
    )
  },
})
