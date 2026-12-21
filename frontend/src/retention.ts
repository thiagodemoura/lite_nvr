interface Current { default_days: number; config_days: number; cameras: { name: string; days: number }[] }
interface Next { default_days: number; cameras: Record<string, number> }

// Whether saving would keep some recordings for less time (0 = use the default).
export function shortensRetention(current: Current, next: Next): boolean {
  const oldDefault = current.default_days || current.config_days
  const newDefault = next.default_days || current.config_days
  return newDefault < oldDefault
    || current.cameras.some(c => (next.cameras[c.name] || newDefault) < (c.days || oldDefault))
}
