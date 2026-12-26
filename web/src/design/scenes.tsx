import { useState } from "react";
import clearDesk from "./scenes/clear-desk.webp";
import closedToolbox from "./scenes/closed-toolbox.webp";
import deskByWindow from "./scenes/desk-by-window.webp";
import deskStrip from "./scenes/desk-by-window-strip.webp";
import emptyBoard from "./scenes/empty-board.webp";
import emptyShelf from "./scenes/empty-shelf.webp";
import emptyTray from "./scenes/empty-tray.webp";
import looseCable from "./scenes/loose-cable.webp";
import roomAtDusk from "./scenes/room-at-dusk.webp";
import sideDesk from "./scenes/side-desk.webp";
import twoChairs from "./scenes/two-chairs.webp";

/**
 * The painted pictures: whole scenes in ink, with light and shadow and one coral thing.
 * docs/brand.md says how they are made. Each has its size, so that the page doesn't jump.
 */
const scenes = {
  "clear-desk": { file: clearDesk, width: 640, height: 400 },
  "closed-toolbox": { file: closedToolbox, width: 640, height: 400 },
  "desk-by-window": { file: deskByWindow, width: 1120, height: 630 },
  "desk-by-window-strip": { file: deskStrip, width: 1672, height: 523 },
  "empty-board": { file: emptyBoard, width: 640, height: 400 },
  "empty-shelf": { file: emptyShelf, width: 640, height: 400 },
  "empty-tray": { file: emptyTray, width: 640, height: 400 },
  "loose-cable": { file: looseCable, width: 640, height: 400 },
  "room-at-dusk": { file: roomAtDusk, width: 880, height: 1320 },
  "side-desk": { file: sideDesk, width: 640, height: 400 },
  "two-chairs": { file: twoChairs, width: 640, height: 400 },
} as const;

export type SceneName = keyof typeof scenes;
export const sceneNames = Object.keys(scenes) as SceneName[];

type SceneProps = {
  name: SceneName;
  /** What it shows, if that helps. Decoration has no text, and screen readers pass it by. */
  text?: string;
  /**
   * "tall" stands beside a form and fills the height. "small" stands above a few words.
   * "wide" opens a page.
   */
  size?: "tall" | "small" | "wide";
  /** Not on a narrow screen, where what people came for must stay at the top. */
  wideOnly?: boolean;
};

/** A painted scene. Its paper stays light in dark colors, so it has a frame. */
export function Scene({ name, text = "", size, wideOnly }: SceneProps) {
  const { file, width, height } = scenes[name];
  const [missing, setMissing] = useState<SceneName>();
  if (missing === name) return null;
  const classes = ["w-scene"];
  if (size) classes.push(`w-scene-${size}`);
  if (wideOnly) classes.push("w-scene-wide-only");
  return (
    <img
      className={classes.join(" ")}
      src={file}
      width={width}
      height={height}
      alt={text}
      decoding="async"
      onError={() => setMissing(name)}
    />
  );
}
