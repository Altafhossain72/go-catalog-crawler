# Data Dictionary & Specification Field Mapping

This document maps every requirement from the **catalog specification (pages 1–6)** to the live **`www.adidas.jp`** Next.js storefront API and the output Excel workbook (`output/adidas_jp_men_products.xlsx`).

## Storefront Migration Findings (Original Spec vs. Live Site)

| Original Spec Reference | Live `www.adidas.jp` Reality |
|---|---|
| `https://shop.adidas.jp/men/` | 301-redirects to `https://www.adidas.jp/men` |
| `https://shop.adidas.jp/products/HB9386/` | 301-redirects to `https://www.adidas.jp/.../HB9386.html` |
| `.itemTagsPosition` / `pdp_tag_cloud` (PDF p.6) | Removed in Next.js migration. Replaced by synthesized comma-separated `Keywords` from breadcrumbs, `plp_url` tags, `product_types`, `sport_ids`, `collections`, `genericProductType`, `ecomTechnologies`, `sustainability`, `category`, and `color` (raw `division` slugs explicitly dropped). |
| Bazaarvoice `BVRRRatingRadioImage` HTML (PDF p.5) | Replaced by `/gw/prd/reviews/{productId}/statistics/{modelNumber}` (apparel: `Fit`/`Length`/`Comfort`/`Quality`; footwear: `Size`/`Width`/`Comfort`/`Quality`) and `/api/models/{modelNumber}/reviews` (`reviewSummaries.summary` for AI summary; `customQuestions` carries optional Age/Gender/Activity on 38 reviews, no per-review fit sub-ratings). |
| Size guide button / table (PDF p.3) | Backed by `/size-chart/api/size-chart/{size_chart_id}?locale=ja_JP&productId={productId}` containing **both** product-specific `garment-measurement` (`component.table`, 実寸サイズ) and matching reference `size-guide` (`component.items[].table`). All 207 apparel products were fetched per `productId` (**204/207** carry `garment-measurement`, **1,141 distinct `(LabelSize, AllMeas)` tuples**, **12/12 measurement keys normalized**). Footwear (30) returns `size-chart-NA`. The 13 pet-wear accessories (`ペットウエア`) surfaced by adidas.jp's `/men/` taxonomy endpoint are excluded via `adidas.IsPetWear`. |
| `ratingCount: -99` | Storefront sentinel for "no ratings yet"; normalized to `0`. |
| `PREVIEW` availability status | Unreleased preview items are excluded from `Available Sizes` and `In-Stock Products`. |
| Shared `model_number` reviews | Adidas JP shares reviews across colorways sharing a `model_number`. `Reviews` fetches the latest 10/product (`ja_JP`: 55 prods / 224 rows; `en*` fallback: 99 prods / 746 rows) totaling 970 product×review joins (**732 unique `Review ID`s**), explicitly disclosed in `Summary`. |

## Final Workbook Summary (`output/adidas_jp_men_products.xlsx`)

| Sheet | Rows (data) | Cols | Key Notes |
|---|---:|---:|---|
| `Summary` | — | 6 | 36 cached data formulas (all 13 KPIs formula-driven), 7 native internal `Location` tab nav links, Division/Category/Gender (`M`/`U`) breakdowns, fits 1 landscape page |
| `FieldGuide` | 20 | 6 | Full specification p.1–6 → API → Sheet/Column mapping with live fill-rate coverage, fits 1 landscape page |
| `Products` | 237 | 56 | Sorted `clothing` → `shoes` (`0` pet-wear); 9 Row-1 bands; 237 single-cell embedded thumbnails (`AA`); 474 native hyperlinks; JP (`AN:AO`) & Global (`AP:AT`) review stats separated; `Width Avg` (`AX`) fixed for JP `id="Comfort"`/`label="幅"`; live cached `Sale %`, `Image Count`, & `COUNTIF`/`COUNTIFS` links; true blank numeric cells |
| `SizeChart` | 3,490 | 19 | 12/12 keys normalized: splits `袖丈` (799) vs `ラグラン・総袖丈` (542); adds `袖口幅` (727) & `フード長さ` (106); 1,834 `garment-measurement` + 1,656 `size-guide` |
| `ProductImages` | 2,114 | 7 | 1NF gallery table (1 row/unique image; `w_600`/`w_1200` dupes collapsed); native boolean `Is Primary`; 4,228 native hyperlinks (every `Image URL` & `Product Detail URL` clickable) |
| `CoordinatedProducts` | 945 | 14 | CTL only; live cached `Discount %`; 1,890 native hyperlinks |
| `Reviews` | 970 | 19 | 732 unique `Review ID`s; native boolean `Recommended`; `Reviewed Color`; 4 empty per-review sub-rating cols removed; dynamic row heights (up to 409pt) |
| `CrawlAudit` | 237 | 8 | 237/237 `COMPLETED`, 0 failed, 0 DLQ, 0 skipped; Row-1 bands |

## Complete Field-to-Sheet Mapping

| PDF Page | Requested Field | Live API Source | Workbook Sheet & Column |
|---|---|---|---|
| p.1 | Men's product URL (200–300 items) | `/api/search/tf/taxonomy?query=メンズ-ウェア・服` (+ sneakers) | `Products` → `Product Detail URL` |
| p.2 | Breadcrumb (Category) | Taxonomy `breadcrumbs[]` / detail `plp_url` | `Products` → `Breadcrumb (Category)` |
| p.2 | Image URL(s) & Preview | Detail `_embedded.thumbnail_image`, `gallery_media[]` | `ProductImages` sheet (`Image URL`, clickable) + `Products` → `Primary Image URL`, `Image Preview` (embedded `160×160` auto-fit thumbnail), `Image Count` |
| p.2 | Category | Detail `category` | `Products` → `Category` |
| p.2 | Product name | Detail `product_name` | `Products` → `Product Name` |
| p.2 | Pricing | Detail `original_price`, `pricing.info[]` | `Products` → `Currency`, `Original Price (JPY)`, `Sale Price (JPY)`, `Price Ex-VAT (JPY)`, `Sale %` |
| p.2 | Available size | `/api/products/{id}/availability` (`IN_STOCK` / `availability > 0`; excludes `PREVIEW`) | `Products` → `Availability Status`, `Available Sizes`, `All Sizes` |
| p.2 | Sense of the size | Review stats `ratings_averages[id=Fit]` (apparel) / `[id=Size]` & `[id=Width]` (or JP `id=Comfort` with `label=幅`) | `Products` → `Sense of Size (Fit/Size)`, `Fit Avg (/5)`, `Size Avg (/5)`, `Width Avg (/5)`, `Model Fit Info` |
| p.2 | Coordinated product | `/gw/prd/recommendations/products/{id}/ctl,ymal` (`rec_type=="ctl"`) | `CoordinatedProducts` sheet (`Original Price (JPY)`, `Sale Price (JPY)`, `Price Ex-VAT (JPY)`, SKU, image, URL) |
| p.3 | Title of description | Detail `description.title`, `description.subtitle` | `Products` → `Description Title`, `Description Subtitle` |
| p.3 | General description (itemization) | Detail `description.bullets[]` | `Products` → `Description Bullets` |
| p.3 | General description (text) | Detail `description.text` | `Products` → `General Description` |
| p.3 | **Size information (ordered sequence)** | `/size-chart/api/size-chart/{size_chart_id}?locale=ja_JP&productId={id}` | `SizeChart` sheet (`Source Type` [`garment-measurement` / `size-guide`], `Section Title`, `Sequence #`, `Label Size`, `Chest (胸囲)`, `Back Length (うしろ着丈)`, `Sleeve (袖丈)`, `Raglan / Total Sleeve (ラグラン・総袖丈)`, `Cuff Width (袖口幅)`, `Hood Length (フード長さ)`, `Waist (ウエスト)`, `Rise (股上)`, `Inseam (股下)`, `Hip (ヒップ)`, `Hem (裾回り)`, `All Measurements (Ordered)`) + compact `[実寸]`/`[参考サイズ]` summary on `Products` |
| p.3–4 | Special function & description | Detail `features[]`, `description.highlights[]` (polymorphic strings or objects), taxonomy `ecomTechnologies[]` (formatted) | `Products` → `Special Functions` |
| p.4 | Rating | Taxonomy `rating` (JP page) + review stats `average_overall_rating` (Global) | `Products` → `JP Rating (Avg)` (`AN`), `Global Rating (Avg)` (`AP`) |
| p.4 | Number of Reviews | JP `totalResults` / taxonomy `ratingCount` + review stats `total_review_count` (Global) | `Products` → `JP Reviews` (`AO`), `Global Total Reviews` (`AQ`) |
| p.4 | Recommended rate | `recommended_count / (recommended_count + not_recommended_count) * 100` (Global syndication only; JP-only totals absent upstream) | `Products` → `Global Recommended` (`AR`), `Global Not Recommended` (`AS`), `Global Rec Rate (%)` (`AT`) |
| p.4–5 | Individual review (Date, Rating, Title, Text, Reviewer ID) | `/api/models/{model}/reviews` (latest 10/product) | `Reviews` sheet (`Review ID`, `Reviewer ID`, `Reviewed Color`, `Date (Formatted)`, `Submission Time (ISO)`, `Locale`, `Rating (/5)`, `Recommended`, `Review Title`, `Review Description`, `Helpful Votes`) |
| p.5 | Sub-ratings (Fit, Size, Length, Width, Quality, Comfort) | Review stats `ratings_averages[]` (per-review Fit/Length/Quality/Comfort absent in `customQuestions`) | `Products` (avg `/5` columns) & `Reviews` (6 product avg context columns at `N..S`) |
| p.5 | AI Review Summary | `/api/models/{model}/reviews` (`reviewSummaries.summary`) | `Products` → `AI Review Summary` |
| p.6 | Keywords (comma-separated in one column) | Synthesized from live API metadata | `Products` → `Keywords (comma-separated)` |
| Audit | Job durability, errors & completeness | WAL state machine & `MissingSections` | `CrawlAudit` sheet & `Products` → `Missing Sections` |
