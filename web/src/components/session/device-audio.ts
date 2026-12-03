import {
  audioAutoplayAllowed,
  audioSupported,
  type LiveScreen,
  useAudioStream,
  useScreenLive,
} from "@holtdroid/device-screen"
import { useQuery } from "@tanstack/react-query"
import { useState } from "react"
import { displayURL } from "@/components/session/live-screen"
import { useUserActivation } from "@/hooks/use-user-activation"
import { setScreenPrefs, useScreenPrefs } from "@/lib/screen-prefs"

export function useDeviceAudio(provider: string, id: string, live: LiveScreen) {
  const { audio: wanted } = useScreenPrefs()
  const screenLive = useScreenLive(live)
  const clicked = useUserActivation()
  const supported = useQuery({ queryKey: ["audio-supported"], queryFn: audioSupported, staleTime: Infinity }).data
  const autoplay = useQuery({
    queryKey: ["audio-autoplay"],
    queryFn: audioAutoplayAllowed,
    staleTime: Infinity,
    enabled: !clicked,
  }).data
  const activated = clicked || autoplay === true
  const [unavailable, setUnavailable] = useState<string | null>(null)
  const on = wanted && unavailable === null
  const active = on && supported === true && screenLive && activated
  const { connected, error: lastError } = useAudioStream(
    active ? displayURL(provider, id, "audio") : null,
    setUnavailable,
  )

  const setOn = (v: boolean) => {
    if (v) setUnavailable(null)
    setScreenPrefs({ audio: v })
  }

  const status =
    supported === false
      ? "This browser can't play the device audio"
      : unavailable !== null
        ? `${unavailable}. Turn it on to try again`
        : !wanted
          ? "Off: the device's sound doesn't play here"
          : connected
            ? "Playing in this tab"
            : !activated
              ? "Starts after your first click on the page"
              : !screenLive
                ? "Starts with the screen"
                : lastError
                  ? `Reconnecting: ${lastError}`
                  : "Connecting…"

  return {
    supported: supported === true,
    wanted,
    on,
    connected,
    waitingForClick: on && supported === true && screenLive && !activated && autoplay === false,
    status,
    setOn,
  }
}
