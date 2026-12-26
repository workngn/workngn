/** The page on GitHub with the files of a version. A beta comes from .github/beta.sh, which names its tag in another way. */
export function releasePage(version: string) {
  const tag = version.includes("-beta.")
    ? `beta-${version.replace("-beta.", "-")}`
    : `v${version}`;
  return `https://github.com/workngn/workngn/releases/tag/${tag}`;
}

/**
 * The runner's files that belong to the server's version, for each kind of computer. scripts/release.sh
 * makes and names them. A beta has them too. A server that isn't a release, such as "dev", has none.
 */
export function runnerFiles(version: string) {
  if (!/^\d+\.\d+\.\d+(-beta\.\d+)?$/.test(version)) return [];
  return [
    { computer: "Mac with an Apple chip", system: "macos-arm64" },
    { computer: "Mac with an Intel chip", system: "macos-amd64" },
    { computer: "Linux, most computers", system: "linux-amd64" },
    { computer: "Linux on ARM", system: "linux-arm64" },
  ].map(({ computer, system }) => ({
    computer,
    file: `workngn-runner-${version}-${system}.tar.gz`,
  }));
}
