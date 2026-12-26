import { ContactAvatar } from "@popcan/ui"

export const AppMark = ({ title, small }: { title: string; small?: boolean }) => (
  <ContactAvatar
    name={title}
    size={small ? "sm" : "lg"}
    className={small ? "size-4.5 rounded-sm text-[0.5rem]" : "rounded-xl"}
  />
)
