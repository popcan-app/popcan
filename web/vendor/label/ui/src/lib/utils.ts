import { createCn } from "cn/config"

export const cn = createCn({
  extend: {
    theme: {
      text: ["label", "body", "title"],
      radius: ["sm-plus", "md-plus", "lg-plus"],
      shadow: ["raise", "raised", "card", "float", "overlay", "indicator", "dialog", "tile", "pass", "badge"],
    },
  },
})
