import { Icon } from "@astryxdesign/core/Icon";
import { HStack, Stack } from "@astryxdesign/core/Layout";
import { ToggleButton } from "@astryxdesign/core/ToggleButton";
import { colorVars, radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
import { CheckCircleIcon, SpeakerWaveIcon, SpeakerXMarkIcon } from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { createContext, useEffect, useRef, useState } from "react";
import { t } from "../../i18n";
import { motionStyles } from "../motion";

type Cue = "select" | "clear" | "confirm";
export const Feedback = createContext<(cue: Cue) => void>(() => {});

function sound(output: AudioContext | null, cue: Cue) {
  if (!output || output.state === "closed") return;
  function note(pitch: number, delay: number, duration: number) {
    if (!output) return;
    const at = output.currentTime + delay;
    const oscillator = output.createOscillator();
    const volume = output.createGain();
    oscillator.frequency.value = pitch;
    volume.gain.setValueAtTime(0, at);
    volume.gain.linearRampToValueAtTime(0.036, at + 0.003);
    volume.gain.exponentialRampToValueAtTime(0.0001, at + duration);
    oscillator.connect(volume).connect(output.destination);
    oscillator.start(at);
    oscillator.stop(at + duration);
  }
  if (cue === "confirm") {
    note(988, 0, 0.12);
    note(1319, 0.064, 0.28);
    note(2638, 0.065, 0.08);
  } else {
    note(cue === "select" ? 659 : 440, 0, 0.065);
  }
}

const ripple = stylex.keyframes({
  from: { opacity: 0.9, transform: "scale(0.7)" },
  to: { opacity: 0, transform: "scale(1.9)" },
});

const styles = stylex.create({
  mark: { position: "relative", color: colorVars["--color-success"] },
  ring: {
    position: "absolute", inset: 0, borderRadius: radiusVars["--radius-full"],
    borderWidth: 2, borderStyle: "solid", borderColor: colorVars["--color-success"],
    animationName: ripple, animationDuration: "var(--motion-fluid)", animationFillMode: "both",
    animationTimingFunction: "var(--ease-apple)", pointerEvents: "none",
    "@media (prefers-reduced-motion: reduce)": { display: "none" },
  },
});

export function useFeedback() {
  const output = useRef<AudioContext | null>(null);
  const [enabled, enable] = useState(false);
  const [confirmed, confirm] = useState(0);
  const [available, allow] = useState(() => typeof AudioContext !== "undefined");
  useEffect(() => () => {
    void output.current?.close();
    output.current = null;
  }, []);
  useEffect(() => {
    if (!confirmed) return;
    const timer = window.setTimeout(() => confirm(0), 1400);
    return () => window.clearTimeout(timer);
  }, [confirmed]);

  function quiet() {
    void output.current?.close();
    output.current = null;
    enable(false);
  }

  function play(cue: Cue) {
    if (cue === "confirm") confirm(n => n + 1);
    try {
      sound(output.current, cue);
    } catch {
      quiet();
      allow(false);
    }
  }

  function toggle(next: boolean) {
    if (!next) return quiet();
    try {
      output.current = new AudioContext();
      enable(true);
      play("select");
    } catch {
      allow(false);
    }
  }

  const controls = (
    <>
      {!!confirmed && (
        <HStack key={confirmed} aria-hidden="true" xstyle={[styles.mark, motionStyles.popEnter]}>
          <Stack xstyle={styles.ring} />
          <Icon icon={CheckCircleIcon} size="md" />
        </HStack>
      )}
      {available && <ToggleButton isIconOnly label={t("Sound effects")} size="sm" isPressed={enabled} onPressedChange={toggle}
        icon={<Icon icon={SpeakerXMarkIcon} size="sm" />} pressedIcon={<Icon icon={SpeakerWaveIcon} size="sm" />} />}
    </>
  );
  return { play, controls };
}
