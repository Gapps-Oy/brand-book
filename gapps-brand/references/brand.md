# Brand

## Promise and values

The promise is "Ihmiskeskeistä techiä". Gapps makes work smooth and secure, with people first.

People come before technology. Everything starts from the person, and the aim is joy in new ways of working. Gapps builds a culture of development by planting the seed of a culture of smoothness and developing daily processes together with the customer. Change is never finished, so change management is a shared journey rather than a project.

The site backs this with 15 years of experience, over 600 customers and the Google Cloud Partner of the Year 2025 award in Finland.

## Tone

The tone is warm and relaxed, partly colloquial but never sloppy. Concrete comes before abstract, and numbers, customer names and quotes carry the trust. Gapps speaks to one reader as "sinä" and about itself as "me".

## Titles

Gapps titles are in English. Use the current title, never the old one.

| Title | Not |
|---|---|
| Service Lead | Service Manager |
| Support Engineer | Functional Support Agent |
| AppOps Engineer | DevOps Engineer with AppOps in brackets |
| Project Engineer or Project Architect | Project Consultant |
| Major Incident Manager | |

Write a full title as title, team and unit separated by commas: "Maija Meikäläinen, Service Lead, Secure Infrastructure & Platform, Essentials". In Finnish text the title follows the name after a comma in the same way.

Service names follow the same rule: Operational Support, not Functional Support, Service Fee, not fixed-fee, and Maintenance Window, not Event Window. <!-- check-text: ignore -->

## Logo

The logo in `assets/logo.svg` has a blue mark `#0421D5` and the black wordmark "Gapps" and is 131×32. The all-white `assets/logo-white.svg` goes on blue or dark backgrounds. Never recolour, stretch or rotate the logo or add effects to it.

## Colours

| Token | Value | Use |
|---|---|---|
| `--gapps-blue` | `#0421D5` | brand colour, buttons, links, logo mark |
| `--gapps-navy` | `#15295A` | dark surfaces and headings on light tints |
| `--gapps-orange` | `#FF5C38` | accent, used sparingly, see contrast below |
| `--gapps-black` | `#000000` | body text |
| `--gapps-white` | `#FFFFFF` | background, text on blue |
| `--gapps-cream` | `#FBF8F3` | warm section background |
| `--gapps-mist` | `#EEF8F9` | cool section background |

Contrast on white is 3.07:1 for orange, below the WCAG AA 4.5:1 for normal text. Use orange only for decoration, icons or text of at least 24 px. Blue on white is 9.62:1 and white on navy 14.03:1, both fine for any text.

The hero uses a strong yellow photo background with a white pattern. Its exact value lives in the image, not in CSS, so it is not a token.

## Typography

Inter is used for everything, in weights 400, 500, 600, 700 and 800. Headings are set in 800, body text in 400 and buttons in 600. Body text on the web page is large and airy, 25 px with a line height of 1.4.

The font ships in `assets/fonts` under the SIL Open Font License 1.1. `styles/base.css` loads the WOFF2 files for web pages, and the TTF files can be installed for documents and slides. Keep `OFL.txt` next to the fonts when they are copied or shared.

## Imagery

Images show real people at work, cropped close against a bold coloured background. Customer stories always carry the person's name and title.
