/** The name and address of the site. To rename it, change them here, then run: pnpm drawings */
export const site = {
  name: "Workngn",
  address: "https://workngn.ai",
  code: "https://github.com/workngn/workngn",
  tagline: "The all-in-one workspace for people and agents.",
  summary:
    "The all-in-one workspace for people and agents, on your own server. Team chat and tickets, with coding agents planned. The code is public, and there is no release yet.",
};

/** The name with the first sentence, for titles and the sharing picture. */
export const nameAndTagline = `${site.name}: ${site.tagline[0]?.toLowerCase()}${site.tagline.slice(1).replace(/\.$/, "")}`;

/** The address as people read it: workngn.ai */
export const shortAddress = site.address.replace("https://", "");
