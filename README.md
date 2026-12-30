# Theatregator

[![Test and deploy](https://github.com/andrewmacheret/theatregator/actions/workflows/deploy.yml/badge.svg)](https://github.com/andrewmacheret/theatregator/actions/workflows/deploy.yml) [![Canary](https://github.com/andrewmacheret/theatregator/actions/workflows/canary.yml/badge.svg)](https://github.com/andrewmacheret/theatregator/actions/workflows/canary.yml) [![License](https://img.shields.io/badge/license-MIT-lightgray.svg)](https://github.com/andrewmacheret/theatregator/blob/main/LICENSE.md)

One compact list of the theatre shows around Seattle, from Tacoma to Everett, read once a day from the theatres' own sites. It covers plays, musicals, opera, dance, comedy, improv, cabaret, burlesque, circus and readings by professional, community, college and youth groups, plus the comedy clubs.

Live at [andrewmacheret.com/projects/theatregator](https://andrewmacheret.com/projects/theatregator).

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="www/screenshot-dark.png">
  <img alt="Theatregator, with a row of filters above a list of shows, one thin row each" src="www/screenshot.png">
</picture>

## Using it

- Each show is one row, sorted by its next performance. Click a row for a bigger poster, the full description, the performances we know about and links to where the information came from.
- **Tickets?** means we don't know whether it's sold out. The link goes to the theatre's site, which will tell you.
- The column headings are filters. In their menus, check what you want to see, or press **hide** to leave out every show with that. With nothing checked, you see everything. **Select all** is a quick way to start when you want to uncheck a few.
- Point at a type to see what it means. Cabaret is a set of acts in a nightclub setting, and burlesque is striptease as theatre. **Other** means the theatre hasn't said what kind of show it is yet.
- For distance, type an address or press the location button. Shows within 15 miles in a straight line stay, along with any we can't place. The address is saved only in your browser, and [Nominatim](https://nominatim.org/) (OpenStreetMap) looks it up.
- **Closing soon** shows what ends within two weeks.
- The filters are in the URL, so you can share or bookmark them. If the URL has none, the page starts with the ones you used last.
- The star marks a show you're interested in. Those, your address and the distance stay in your browser, never in the URL.

| URL parameter | Values |
|---|---|
| `q` | Words to search for |
| `when` | `today`, `weekend`, `week` (7 days) or `month` (30 days) |
| `from`, `to` | `YYYY-MM-DD`, instead of `when` |
| `type`, `group`, `venue` | What to show, like `play,musical`. `*,-play` is everything but plays |
| `tickets` | `on-sale`, `some-left`, `sold-out` or `unknown`, in the same way |
| `hide` | What to leave out, like `type.youth,venue.paramount-theatre` |
| `closing` | `1` |

## How it works

```mermaid
flowchart LR
  Sites[Theatre sites] --> Lambda[Daily Lambda]
  Lambda -->|changed pages| Gemini
  Gemini --> Lambda
  Lambda <--> State[Private S3 bucket]
  Lambda --> Data[shows.json and posters in S3]
  Data --> Page
```

There's no API or database. A Go Lambda (`cmd/update`) writes `shows.json` and small posters next to the page, and the page (`www/`, no libraries) filters them in the browser.

Every theatre's site is different, and few publish their shows in a format made for programs. So an AI agent read them all once to make the first list, which is in `internal/shows/seed.json` with the pages to watch. Then, every day, the Lambda:

1. Downloads about 650 pages, waiting 2 seconds between pages on the same site.
2. Compares each page with the last time. Most haven't changed.
3. Asks Gemini to read the ones that did, up to 10 calls a day to stay in its free tier, and only in the first 10 minutes. The rest wait for the next day.
4. Checks the answer against the page, and drops dates and links that aren't on it.
5. Publishes the list, with copies of any new posters.
6. Sends an email if a site stops working or a page couldn't be read, but only the first time.

It's meant to run for years without much help:

- It follows links on the groups' home pages to new season pages (like "2027-28 Season"), and stops reading the old ones it found when their season is over.
- It asks Google which Gemini models exist, and switches to another free one if the one it uses is retired.
- On the first run of each month, it emails a summary: what's still broken, which groups have had no shows for 45 days, producers named in other listings that might be new groups to add, venues that aren't on the map, and pages it found. New groups are never added without a person. To change how often it's sent, change `summaryMonths` in `internal/job/summary.go`.

The list leaves out concerts, films, podcasts, author talks, classes and open mics. It also leaves out sites and ticket systems that don't allow programs, which is why many shows say **Tickets?**. Each show in `shows.json` lists its `sources`.

If you run a theatre and something is wrong or missing, please [open an issue](https://github.com/andrewmacheret/theatregator/issues).

## Working on it

```sh
go test ./... && node --test

# Read the live sites without AI and write to out/ (takes about 4 minutes)
go run ./cmd/update
ln -s ../out/data www/data

# Then open http://localhost:8000
python3 -m http.server --directory www
```

To add a group, add it to `internal/shows/seed.json` like this:

```json
{ "name": "Example Theatre", "url": "https://example.org/", "unread": true }
```

The next run looks for its show pages from there. If it can't find them, list them in `pages`. Gemini reads up to two new groups first each day, before the groups with changes, and any others last. To drop a group that closed, delete its entry.

For a comedy club whose pages have a schema.org `Event` for every show, add `"events": "comedy"` and its `pages`. The Lambda then copies the events without Gemini.

- Shows added to a group in `seed.json` join the live list on the next run, once. To correct a show's types, add its id to `types` there.
- `internal/shows/types.go` has the types and what they mean. Gemini gets those descriptions, and the page reads them from `shows.json`.
- `internal/shows/venues.json` has each venue's name and coordinates, for the Venue filter and distances. The monthly email lists venues that aren't in it.

## Deploy

Pushes to `main` run the tests, update the Lambda, copy `www/` to `s3://andrewmacheret.com/projects/theatregator` and clear the CloudFront cache (see `.github/workflows/deploy.yml`). The workflow signs in to AWS with GitHub OIDC using the IAM role in the `AWS_ROLE_ARN` repo variable, and reads the CloudFront distribution ID from the `CLOUDFRONT_DISTRIBUTION_ID` repo variable.

## Run your own copy

Follow the [shared steps](https://github.com/andrewmacheret/andrewmacheret.com#running-your-own-copy-of-a-project) for hosting, the deploy workflow and the Lambda. Specific to this project:

- Function `Theatregator`: `provided.al2023` on arm64, 1024 MB, 15 minute timeout, reserved concurrency 1 and no async retries. A run takes about 10 minutes, mostly waiting for sites and Gemini, so a month uses about 5% of the free tier.
- EventBridge rule `TheatregatorRefresh`, `cron(0 10 * * ? *)` (UTC), with no input.
- A private bucket for the Lambda's state.
- A [Gemini API key](https://aistudio.google.com/apikey) in an SSM SecureString parameter.
- An SES identity to send email from.
- The Lambda's environment variables, which aren't in git:

| Variable | What it is |
|---|---|
| `STATE_BUCKET` | The private bucket |
| `SITE_BUCKET`, `SITE_PREFIX` | Where to publish, like `andrewmacheret.com` and `projects/theatregator/data/` |
| `GEMINI_KEY_PARAMETER` | The name of the SSM parameter |
| `EMAIL_FROM`, `EMAIL_TO` | Addresses for the problem and summary emails |

- The Lambda's role can read and write the private bucket, write to the page's `data/` folder, read the SSM parameter, send email from that address, and write its logs.
- The deploy role can update the function's code, write to the page's folder except `data/`, and clear the CloudFront cache.

## Health check

Once a day, the Canary workflow (`.github/workflows/canary.yml`) checks the page, its scripts and styles, and that the Lambda published a full list in the last 50 hours. It's started by [andrewmacheret/canary](https://github.com/andrewmacheret/canary).

## Screenshots

`www/screenshot.png` is used for this README and for link previews (`og:image`). `www/screenshot-dark.png` is the README screenshot for GitHub's dark theme.

## Built with LLM tools

This project was written with LLM coding tools: an AI agent wrote the code, tests and this README, directed by a human. Treat it like any other code from the internet and read it before you rely on it.

## License

[MIT](LICENSE.md)
