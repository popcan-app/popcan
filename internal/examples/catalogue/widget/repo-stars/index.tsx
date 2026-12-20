import { defineWidget, source, useSource, Face, Row } from "popcan/widgets"

export const meta = { name: "Repository stars", hosts: ["api.github.com"] }

export const repo = source({ every: "6h", retry: "transient" }, async ({ config }) => {
  const r = await fetch(`https://api.github.com/repos/${config.repo}`, {
    headers: { accept: "application/vnd.github+json" },
  }).then((x) => x.json())
  return { stars: Number(r.stargazers_count), forks: Number(r.forks_count), issues: Number(r.open_issues_count) }
})

const short = (n: number) =>
  n >= 10_000 ? `${(n / 1000).toFixed(0)}k` : n >= 1000 ? `${(n / 1000).toFixed(1)}k` : String(n)

export default defineWidget({
  title: "Stars",
  sizes: ["s", "m"],
  config: { repo: "golang/go" },
  render({ size, config }) {
    const { data, stale } = useSource(repo)
    const name = config.repo.split("/").pop() ?? config.repo
    if (!data) return <Face big="-" label={name} picture={{ icon: "star" }} />
    return (
      <Face
        layout="plain"
        palette="black"
        picture={{ icon: "star" }}
        big={short(data.stars)}
        label={name}
        note={stale ? "Updated earlier" : undefined}
      >
        {size === "m" && <Row title="Forks" value={short(data.forks)} />}
        {size === "m" && <Row title="Open issues" value={short(data.issues)} />}
      </Face>
    )
  },
})
