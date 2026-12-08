# Process-Food Batch Yield Ledger

Log each production batch — inputs and their supplier lots, process losses at each stage, finished output — and get the true yield %, the real cost per finished kilogram, batch-to-batch consistency, and a lot trace. One Go binary, standard library only, runs on your own machine.

Part of [Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/), free open-source tools for micro and small businesses in India and the Philippines.

Explainer and worked example: https://sreenivas-sadhu-prabhakara.github.io/process-food-batch-yield-ledger/

## What it does

- **Per batch:** yield % (output ÷ input), recorded losses by stage (roasting/frying/drying moisture, grinding dust, sieve rejects, drained brine or oil, spillage, QC samples), mass balance (input − losses − output, flagged outside a tolerance), net cost (material + process cost − value recovered from sold or reused losses), and cost per finished kg beside the raw-material cost per input kg.
- **Per product:** weighted yield and cost per kg, mean / standard deviation / CV of yield, min–max, a z-score per batch with outliers flagged, batches below your own target yield, and which loss stage takes the most weight.
- **Pricing:** selling price per kg and per pack from the weighted cost of the last N batches at a chosen margin on selling price (rounded up so the margin is met), and the margin your current pack price is really making.
- **Traceability:** every batch that used a given supplier lot (one step forward), and a suggested batch code `PREFIX-YYMMDD-NN`.
- **Export:** the whole ledger as CSV with every worked figure.

Worked example (pinned in `internal/yield/yield_test.go`): 20 kg of whole spices costing ₹7,000, losses of 1.2 kg roasting moisture, 0.4 kg dust and 0.5 kg sieve rejects (sold for ₹50), ₹900 process cost, 17.75 kg out → yield 88.75 %, net cost ₹7,850, **₹442.25 per finished kg** against ₹350.00 per input kg.

## Who it's for

Spice and masala, pickle, namkeen and snack, and roastery micro-units in India and the Philippines that price by raw-material cost and do not know what moisture loss and wastage do to the cost of a finished kilo.

## The named rules it implements

| Rule | What the tool does with it |
|---|---|
| FSSAI licence / registration — Food Safety and Standards Act, 2006; FSS (Licensing and Registration of Food Businesses) Regulations, 2011 | Keeps batch-wise records of inputs, losses and output. Check your own licence conditions for the records you must keep. |
| Lot / batch identification on pre-packaged food — FSS (Labelling and Display) Regulations, 2020 (India); FDA labelling rules for prepackaged food (Philippines — check the current FDA circular) | Every batch is keyed by the code printed on its packs; codes are validated and a `PREFIX-YYMMDD-NN` code is suggested. |
| PH FDA licence to operate — Food and Drug Administration Act of 2009 (RA 9711); traceability duty — Food Safety Act of 2013 (RA 10611) | One-step-forward trace from supplier lot to your batches. |

No rate, threshold or section number is encoded. The mass-balance tolerance (±1 %) and the outlier threshold (2.0 σ) are this tool's own conventions and are editable in Settings.

## Install and run

Requires Go 1.25 or later.

```sh
go build -o process-food-batch-yield-ledger .
./process-food-batch-yield-ledger                       # http://127.0.0.1:8080/
./process-food-batch-yield-ledger -addr 127.0.0.1:8137 -data ~/batches.json

go test ./...
```

Data lives in one JSON file (`-data`, default `./process-food-batch-yield-ledger-data.json`), written atomically with owner-only permissions. Weights are whole grams and money whole paise/centavos; typed decimals are parsed exactly, with no floating point on money. The tool binds to loopback and makes no outbound network call.

## Scope and accuracy

- A costing aid, not an accounting system, stock ledger, GST/VAT tool or regulatory record in itself. Prices exclude GST/VAT.
- Does not track packaging material, shelf life or expiry dates, and does not trace from batch to customer — keep that in your sales records.
- It knows only what you typed: a loss you did not weigh shows up as unaccounted weight, not as a cause.
- The consistency z-scores start at three batches of a product; with fewer, only targets and mass balance are checked.

## Licence

MIT — see [LICENSE](LICENSE).
