# Fonts

The design system uses two fonts. Both have the SIL Open Font License 1.1, which allows us to send the files ourselves.

| Font            | Used for                           | File                             | Weight of the file | Official source                                                                       |
| --------------- | ---------------------------------- | -------------------------------- | ------------------ | ------------------------------------------------------------------------------------- |
| Inter           | All text, the name, website titles | `InterVariable.woff2`            | 352 KB             | `https://rsms.me/inter/font-files/InterVariable.woff2`                                |
| Source Code Pro | Commands and code                  | `SourceCodeVF-Upright.ttf.woff2` | 90 KB              | `https://github.com/adobe-fonts/source-code-pro`, branch `release`, folder `WOFF2/VF` |

Together they weigh about 442 KB. Each is one file for all weights.

The files are here, as downloaded from those sources on 2026-12-24, with their license texts unchanged:

- `Inter-LICENSE.txt` from `https://github.com/rsms/inter`, file `LICENSE.txt`
- `SourceCodePro-LICENSE.txt` from `https://github.com/adobe-fonts/source-code-pro`, branch `release`, file `LICENSE.md`

A page gets the fonts by loading `fonts.css`. A test fails if a file that `fonts.css` names is missing or is not a font.

The canvas also used Plus Jakarta Sans for the name and website titles. The system does without it: Inter in its heaviest weights does that job, and the pages load one file less.
