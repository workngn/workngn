import type { Channel } from "./channels";
import { ChannelName as Name } from "./design";

/** A channel's name for headings and lists, with the sign of the design in front. */
export function ChannelName({ channel }: { channel: Channel }) {
  return <Name name={channel.name} private={channel.private} />;
}
