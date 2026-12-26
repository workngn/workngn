/** Under every text that agents get, such as instructions and skills. A run keeps the version that it started with. */
export const agentTextWarning = (alone: boolean) =>
  `${alone ? "Don't" : "Everyone here can read this, so don't"} write passwords or anything private. Earlier runs keep the text they got, even after a change.`;
