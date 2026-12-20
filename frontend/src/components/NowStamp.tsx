import { useEffect, useState } from 'react'
import { useI18n } from '../i18n'

// Current date and time over the live video (browser clock; it is not recorded into the video).
export function NowStamp() {
  const { locale } = useI18n()
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), 1000)
    return () => clearInterval(id)
  }, [])
  return <div className="stamp">{new Date(now).toLocaleString(locale)}</div>
}
