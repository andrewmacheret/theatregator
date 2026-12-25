# Seattle Shows

[![Test and deploy](https://github.com/andrewmacheret/seattle-shows/actions/workflows/deploy.yml/badge.svg)](https://github.com/andrewmacheret/seattle-shows/actions/workflows/deploy.yml) [![Canary](https://github.com/andrewmacheret/seattle-shows/actions/workflows/canary.yml/badge.svg)](https://github.com/andrewmacheret/seattle-shows/actions/workflows/canary.yml) [![License](https://img.shields.io/badge/license-MIT-lightgray.svg)](https://github.com/andrewmacheret/seattle-shows/blob/main/LICENSE.md)

One compact list of the theatre shows around Seattle, from Tacoma to Everett, read once a day from the theatres' own sites. It covers plays, musicals, opera, dance, improv, cabaret, circus and readings by professional, community, college and youth groups.

Live at [andrewmacheret.com/projects/seattle-shows](https://andrewmacheret.com/projects/seattle-shows).

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="www/screenshot-dark.png">
  <img alt="Seattle Shows, with a row of filters above a list of shows, one thin row each" src="www/screenshot.png">
</picture>

## Using it

- Each show is one row, sorted by its next performance. Click a row for a bigger poster, the full description, the performances we know about and links to where the information came from.
- **Tickets?** means we don't know whether it's sold out. The link goes to the theatre's site, which will tell you.
- Filter by words, dates, type, city, group, tickets, or **Closing soon** (within two weeks). In the Type menu, check a type to see only that, or press **hide** to leave it out.
- The filters are in the URL, so you can share or bookmark them. If the URL has none, the page starts with the ones you used last.
- The star saves a favorite in your browser. Favorites are never in the URL.

| URL parameter | Values |
|---|---|
| `q` | Words to search for |
| `when` | `today`, `weekend`, `week` (7 days) or `month` (30 days) |
| `from`, `to` | `YYYY-MM-DD`, instead of `when` |
| `type`, `hide` | Types to show or leave out, like `play,musical` |
| `city`, `group` | Cities or groups to show |
| `tickets` | `left` (not known to be sold out) or `sure` (on sale when last checked) |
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

1. Downloads about 630 pages, waiting 2 seconds between pages on the same site.
2. Compares each page with the last time. Most haven't changed.
3. Asks Gemini to read the ones that did, up to 10 calls a day to stay in its free tier.
4. Checks the answer against the page, and drops dates and links that aren't on it.
5. Publishes the list, with copies of any new posters.
6. Sends an email if a site stops working or a page couldn't be read, but only the first time.

It's meant to run for years without much help:

- It follows links on the groups' home pages to new season pages (like "2027-28 Season"), and stops reading the old ones it found when their season is over.
- It asks Google which Gemini models exist, and switches to another free one if the one it uses is retired.
- On the first run of each month, it emails a summary: what's still broken, which groups have had no shows for 45 days, producers named in other listings that might be new groups to add, and pages it found. New groups are never added without a person. To change how often it's sent, change `summaryMonths` in `internal/job/summary.go`.

It leaves out sites and ticket systems that don't allow programs, which is why many shows say **Tickets?**. Each show in `shows.json` lists its `sources`.

If you run a theatre and something is wrong or missing, please [open an issue](https://github.com/andrewmacheret/seattle-shows/issues).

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

The next run looks for its show pages from there and reads them with Gemini. If it can't find them, list them in `pages`. To drop a group that closed, delete its entry.

## Deploy

Pushes to `main` run the tests, update the Lambda, copy `www/` to `s3://andrewmacheret.com/projects/seattle-shows` and clear the CloudFront cache (see `.github/workflows/deploy.yml`). The workflow signs in to AWS with GitHub OIDC using the IAM role in the `AWS_ROLE_ARN` repo variable, and reads the CloudFront distribution ID from the `CLOUDFRONT_DISTRIBUTION_ID` repo variable.

## Run your own copy

Follow the [shared steps](https://github.com/andrewmacheret/andrewmacheret.com#running-your-own-copy-of-a-project) for hosting, the deploy workflow and the Lambda. Specific to this project:

- Function `SeattleShows`: `provided.al2023` on arm64, 1024 MB, 15 minute timeout, reserved concurrency 1 and no async retries. A run takes about 4 minutes, so a month uses about 2% of the free tier.
- EventBridge rule `SeattleShowsRefresh`, `cron(0 10 * * ? *)` (UTC), with no input.
- A private bucket for the Lambda's state.
- A [Gemini API key](https://aistudio.google.com/apikey) in an SSM SecureString parameter.
- An SES identity to send email from.
- The Lambda's environment variables, which aren't in git:

| Variable | What it is |
|---|---|
| `STATE_BUCKET` | The private bucket |
| `SITE_BUCKET`, `SITE_PREFIX` | Where to publish, like `andrewmacheret.com` and `projects/seattle-shows/data/` |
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
