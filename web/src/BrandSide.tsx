import { Scene, Wordmark } from "./design";

/** What stands beside the sign-in form: the name, a picture and one sentence. */
export function BrandSide() {
  return (
    <div className="brand-side">
      <p className="wordmark">
        <Wordmark />
      </p>
      <Scene name="room-at-dusk" size="tall" wideOnly />
      <p className="w-display">
        The all-in-one workspace for people and agents.
      </p>
    </div>
  );
}
