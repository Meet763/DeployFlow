# Website visitor location module

Build a small, self-hosted module that answers “Where are people opening my website, and which pages are they viewing?” Add one script to the site template. The script reports a page opening to your server, which estimates the location from the visitor's public IP address. Open a private report to see page views grouped by country, region, and city.

**What the numbers mean.** A row such as “Pricing · India · Maharashtra · Pune · 18 views” means the pricing page opened 18 times from connections mapped to that area. One person can open a page several times. A VPN or mobile carrier can make a visitor appear in another city. Use country as the default breakdown and label city as approximate. This method works without requesting device coordinates. [IP geolocation accuracy](https://support.maxmind.com/knowledge-base/articles/maxmind-geolocation-accuracy)

## Technology and cost

| Part | Proposed choice | Why it fits |
| --- | --- | --- |
| Website integration | Plain JavaScript served from your website | One small script works across site templates and can call the site's own endpoint. |
| Collector and report | Python with Flask | Two routes cover collection and reporting. If your existing backend supports local MMDB lookups, reuse its language and admin login to avoid running another service. [Flask license](https://flask.palletsprojects.com/en/stable/license/) |
| Location data | DB-IP IP to City Lite in MMDB format | A free, downloadable IP-range database includes country, state or province, and city. Add a visible DB-IP credit and link wherever you display or use its results, as required under its published terms. [Data fields, downloads, and attribution](https://db-ip.com/db/download/ip-to-city-lite) |
| Local lookup | Python package `maxminddb` | Reads the downloaded MMDB file on your own server. Each lookup stays local. [Open-source reader](https://github.com/maxmind/MaxMind-DB-Reader-python) |
| Storage and display | SQLite and an HTML table | One database file holds daily counters. The owner can filter and sort results without a separate analytics service. [SQLite public-domain dedication](https://sqlite.org/copyright.html) |

**Cost assumption.** The software and data are free to use, with no per-lookup fees. Zero additional hosting cost assumes your current host can run a backend and has persistent disk space for the location database and counters. If your website uses static-only hosting, keep the snippet there and route collection to a backend you control. Confirm that hosting is available before budgeting for a free deployment.

## How to attach it

1. On the server, install the reader, download the City Lite MMDB file, and keep it outside the public web directory. Open the database when the application starts.
2. Choose a short list of page names such as `home`, `pricing`, and `product`. Put the script below in the shared layout and have the template supply the page name. This is the proposed interface for the module once built.

   ```html
   <script defer src="/analytics/visitor-location.js" data-page="pricing"></script>
   ```

3. Have the script send one background `POST /analytics/view` with a body such as `{"page":"pricing"}` when the page opens and analytics is enabled under the site's preferences. For a single-page app, trigger the same call after each completed route change and register only one handler for the initial view. Send only the page label. URLs can contain customer IDs, searches, or tokens.
4. Resolve the network address on the server. For a direct connection, use the connection address. Behind a CDN or reverse proxy, configure the exact trusted proxies and use the address they establish. Check this on the deployed site or all visits may appear to come from your hosting provider. [MDN guide to forwarded addresses](https://developer.mozilla.org/en-US/docs/Web/HTTP/Reference/Headers/X-Forwarded-For)
5. Look up the address, increment the matching counter, and return an empty `204` response. Keep the IP in memory only for the lookup and check access-log settings at the application and proxy. If location data is missing, keep the known fields and group missing values under “Unknown.” If the collector is unavailable, the visitor can still use the page.

## What to store and show

Use a `daily_page_views` table with one row per combination of UTC date, page label, country code, region, and city. Make those five fields a unique key. Use a consistent non-null value for missing fields and display it as “Unknown.” Increment `view_count` with one atomic SQLite upsert so simultaneous openings add to the same row correctly.

Expose `GET /admin/visitor-locations` through the existing owner login. Start with the last seven days, show the date basis as UTC, and allow filtering by page and country. Sum the stored counters for the selected period. Show the unknown count so the owner can see how much traffic the location report covers. Include a linked “IP Geolocation by DB-IP” credit on the report. [DB-IP attribution terms](https://db-ip.com/db/lite.php)

The public collection endpoint should accept known page labels only, limit request size and rate, and return a client error for invalid input. Counts are approximate because blocked scripts can miss views and automated traffic can add views. Use one send attempt per opening for the first release. A manual refresh counts as a new view.

## Build order and acceptance checks

| Stage | Deliverable | Check before moving on |
| --- | --- | --- |
| 1. Local lookup | Read the downloaded MMDB and return country, region, and city when available. | Compare sample IPv4 and IPv6 results with records from the same database. Confirm a private or missing address produces “Unknown.” |
| 2. One-page pilot | Install the script on the pricing page and connect the collector to SQLite. | Open it twice and see two views. Disable the collector and check that pricing still loads. Check that analytics storage and logs omit raw IPs and full URLs. |
| 3. Owner report | Add the protected report, date and page filters, and attribution. | Seed two pages and two countries, including one missing city. Check filtered sums against the seed counts and verify a signed-out visitor cannot read the report. |
| 4. Site rollout | Add the script to the shared template and test through the production proxy. | Open two different pages and confirm each increments its own count once. Check that the collector uses the expected client address with a controlled test connection. |
| 5. Monthly refresh | Download the monthly Lite release into a temporary file, verify the published checksum, test lookups, then switch the reader to the new file. | Simulate a failed update and confirm the previous working database still serves lookups. [DB-IP release and checksums](https://db-ip.com/db/download/ip-to-city-lite) |

Start with the one-page pilot on your existing host. It tests the two decisions that matter most before site-wide rollout: whether the server sees the visitor's network address and whether the resulting level of location detail answers your business question.
