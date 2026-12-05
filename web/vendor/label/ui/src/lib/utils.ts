import { createCn } from "cn/config"

export const cn = createCn({
  extend: { theme: { text: ["label", "body"], radius: ["sm-plus", "md-plus", "lg-plus"] } },
})
