import { expect, test } from "bun:test"
import { movedIn, pointed } from "./moved-in"

const drop = (...paths: string[]) => paths.map((path) => ({ path, file: new File([path], path) }))

test("a compose folder comes in without its own name, its passwords and what Popcan writes itself", () => {
  const moved = movedIn(
    drop(
      "web/.env",
      "web/conf/compose.yaml",
      "web/docker-compose.yml",
      "web/nginx.conf",
      "web/docker-compose.override.yml",
    ),
  )
  expect(moved?.compose.name).toBe("web/docker-compose.yml")
  expect(moved?.override?.name).toBe("web/docker-compose.override.yml")
  expect(moved?.env).toBe(true)
  expect(moved?.rest.map((f) => f.path)).toEqual(["conf/compose.yaml", "nginx.conf"])
  expect(movedIn(drop("compose.yaml", "files/a.conf", "GUIDE.md"))?.rest.map((f) => f.path)).toEqual(["a.conf"])
  expect(movedIn(drop("conf/a", "deep/er/compose.yaml"))).toBeUndefined()
})

test("lines that mount a file that came along name it below ./files", () => {
  const text = `services:
  web:
    command:
      - ./run.sh
    volumes:
      - ./nginx.conf:/etc/nginx/nginx.conf
      - "./conf.d:/etc/nginx/conf.d:ro"
      - ./conf.d:/writes
      - ./data:/data
      - type: bind
        source: ./run.sh
        target: /run.sh
      - ./files/old:/old:ro
`
  expect(pointed(text, ["nginx.conf", "conf.d/a.conf", "run.sh"])).toBe(
    text
      .replace("./nginx.conf:", "./files/nginx.conf:")
      .replace('"./conf.d:', '"./files/conf.d:')
      .replace("source: ./run.sh", "source: ./files/run.sh"),
  )
})
