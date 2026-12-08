/* Batch Yield Ledger — the local interface.
 *
 * Every figure is worked out by the Go package behind /api. This file sends
 * what the owner typed, as text, and draws the integers that come back; it
 * does no arithmetic on weights or money, so there is no second copy of the
 * rules to drift from the tested one.
 *
 * Everything is built with createElement and textContent, never innerHTML: a
 * material name or a note is whatever the owner typed and goes into the page
 * as text. */
(function () {
  "use strict";

  /* ---------- helpers ---------- */

  function byId(id) { return document.getElementById(id); }

  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }

  function clear(node) { while (node.firstChild) node.removeChild(node.firstChild); }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message || "";
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
  }

  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }

  function query(params) {
    var parts = [];
    Object.keys(params).forEach(function (k) {
      if (params[k] === undefined || params[k] === null) return;
      parts.push(encodeURIComponent(k) + "=" + encodeURIComponent(params[k]));
    });
    return parts.length ? "?" + parts.join("&") : "";
  }

  function api(method, path, body) {
    var options = { method: method, headers: {} };
    if (body !== undefined) {
      options.headers["Content-Type"] = "application/json";
      options.body = JSON.stringify(body);
    }
    return fetch(path, options).then(function (response) {
      return response.json().then(function (payload) {
        if (!response.ok) throw new Error((payload && payload.error) || ("the tool returned " + response.status));
        return payload;
      });
    });
  }

  /* An integer scaled by 10^places, written out exactly. The server sends
   * grams, minor units and basis points; all are far inside 2^53. */
  function dec(v, places) {
    var neg = v < 0;
    var s = String(Math.abs(v));
    while (s.length <= places) s = "0" + s;
    var whole = places ? s.slice(0, s.length - places) : s;
    var frac = places ? s.slice(s.length - places) : "";
    return { neg: neg, whole: whole, frac: frac };
  }

  function plain(v, places) {
    var d = dec(v, places);
    return (d.neg ? "-" : "") + d.whole + (d.frac ? "." + d.frac : "");
  }

  function grouped(v, places) {
    var d = dec(v, places);
    var locale = state && state.settings.market === "PH" ? "en-PH" : "en-IN";
    var whole = Number(d.whole).toLocaleString(locale);
    return (d.neg ? "−" : "") + whole + (d.frac ? "." + d.frac : "");
  }

  function sym() { return state && state.settings.market === "PH" ? "₱" : "₹"; }
  function money(minor) { return (minor < 0 ? "−" : "") + sym() + grouped(Math.abs(minor), 2); }
  function kg(g) { return grouped(g, 3); }
  function pct(bp) { return grouped(bp, 2) + " %"; }

  function cell(row, text, className) {
    var td = el("td", className, text);
    row.appendChild(td);
    return td;
  }

  function today() {
    var d = new Date();
    var m = String(d.getMonth() + 1), day = String(d.getDate());
    return d.getFullYear() + "-" + (m.length < 2 ? "0" + m : m) + "-" + (day.length < 2 ? "0" + day : day);
  }

  /* ---------- state ---------- */

  var state = null;

  function load() {
    return api("GET", "/api/state").then(function (s) {
      state = s;
      render();
    });
  }

  function render() {
    byId("data-file").textContent = state.dataFile;
    byId("data-path").textContent = state.dataFile;
    document.querySelectorAll(".cur").forEach(function (n) { n.textContent = sym(); });
    byId("tol-text").textContent = "±" + pct(state.settings.toleranceBP);
    byId("sigma-text").textContent = plain(state.settings.sigmaTenths, 1);
    fillList(byId("product-list"), state.products.map(function (p) { return p.product; }));
    fillList(byId("lot-list"), state.lots);
    renderBatches();
    renderProducts();
    renderPriceProducts();
    renderSettings();
  }

  function fillList(list, values) {
    clear(list);
    values.forEach(function (v) { var o = el("option"); o.value = v; list.appendChild(o); });
  }

  /* ---------- tabs ---------- */

  function showTab(name) {
    document.querySelectorAll("[data-tab]").forEach(function (b) {
      var on = b.getAttribute("data-tab") === name;
      b.setAttribute("aria-pressed", on ? "true" : "false");
      byId("panel-" + b.getAttribute("data-tab")).hidden = !on;
    });
  }

  document.querySelectorAll("[data-tab]").forEach(function (b) {
    b.addEventListener("click", function () { flash(""); showTab(b.getAttribute("data-tab")); });
  });

  /* ---------- the batch form ---------- */

  function textInput(value, label, numeric) {
    var input = el("input");
    input.type = "text";
    input.autocomplete = "off";
    input.value = value || "";
    input.setAttribute("aria-label", label);
    if (numeric) input.inputMode = "decimal";
    return input;
  }

  function removeButton(row, label) {
    var td = el("td", "x");
    var b = el("button", "rowbtn danger", "×");
    b.type = "button";
    b.setAttribute("aria-label", label);
    b.addEventListener("click", function () { row.parentNode.removeChild(row); });
    td.appendChild(b);
    return td;
  }

  function addInputRow(line) {
    line = line || {};
    var tr = el("tr");
    var n = byId("inputs").tBodies[0].rows.length + 1;
    [["material", "Material " + n, false, ""], ["lot", "Supplier lot " + n, false, ""],
     ["kg", "Input " + n + " weight in kg", true, "num"], ["cost", "Input " + n + " cost", true, "num"]].forEach(function (f) {
      var td = el("td", f[3]);
      var input = textInput(line[f[0]], f[1], f[2]);
      input.setAttribute("data-k", f[0]);
      td.appendChild(input);
      tr.appendChild(td);
    });
    tr.appendChild(removeButton(tr, "Remove input " + n));
    byId("inputs").tBodies[0].appendChild(tr);
  }

  function addLossRow(line) {
    line = line || {};
    var tr = el("tr");
    var n = byId("losses").tBodies[0].rows.length + 1;
    [["stage", "Loss stage " + n, false, ""], ["kg", "Loss " + n + " weight in kg", true, "num"],
     ["recovered", "Loss " + n + " recovered value", true, "num"], ["note", "Loss " + n + " note", false, ""]].forEach(function (f) {
      var td = el("td", f[3]);
      var input = textInput(line[f[0]], f[1], f[2]);
      input.setAttribute("data-k", f[0]);
      if (f[0] === "stage") input.setAttribute("list", "stage-list");
      td.appendChild(input);
      tr.appendChild(td);
    });
    tr.appendChild(removeButton(tr, "Remove loss " + n));
    byId("losses").tBodies[0].appendChild(tr);
  }

  function readRows(tableId) {
    return Array.prototype.map.call(byId(tableId).tBodies[0].rows, function (tr) {
      var out = {};
      tr.querySelectorAll("input[data-k]").forEach(function (i) { out[i.getAttribute("data-k")] = i.value; });
      return out;
    });
  }

  function resetForm(batch) {
    clear(byId("inputs").tBodies[0]);
    clear(byId("losses").tBodies[0]);
    byId("preview").hidden = true;
    if (!batch) {
      byId("form-title").textContent = "Log a production batch";
      byId("b-product").value = "";
      byId("b-date").value = today();
      byId("b-code").value = "";
      byId("b-code").readOnly = false;
      byId("b-output").value = "";
      byId("b-overhead").value = "";
      byId("b-note").value = "";
      addInputRow(); addInputRow(); addInputRow();
      addLossRow(); addLossRow();
      return;
    }
    byId("form-title").textContent = "Edit batch " + batch.code;
    byId("b-product").value = batch.product;
    byId("b-date").value = batch.date;
    byId("b-code").value = batch.code;
    // The code is the batch's identity; to change it, log a new batch and delete this one.
    byId("b-code").readOnly = true;
    byId("b-output").value = plain(batch.outputGrams, 3);
    byId("b-overhead").value = plain(batch.overheadMinor, 2);
    byId("b-note").value = batch.note || "";
    batch.inputs.forEach(function (i) {
      addInputRow({ material: i.material, lot: i.lot, kg: plain(i.grams, 3), cost: plain(i.costMinor, 2) });
    });
    batch.losses.forEach(function (l) {
      addLossRow({ stage: l.stage, kg: plain(l.grams, 3), recovered: l.recoveryMinor ? plain(l.recoveryMinor, 2) : "", note: l.note });
    });
    addLossRow();
    showPreview(batch.code);
  }

  function showPreview(code) {
    var b = state.batches.filter(function (x) { return x.code === code; })[0];
    if (!b) return;
    var m = b.metrics;
    byId("preview").hidden = false;
    byId("preview-cost").textContent = m.outputGrams > 0 ? money(m.costPerKgMinor) + " per finished kg" : "No output — scrapped";
    var parts = [
      "yield " + pct(m.yieldBP),
      "recorded losses " + pct(m.lossBP),
      "unaccounted " + kg(m.unaccountedGrams) + " kg (" + pct(m.unaccountedBP) + ")" + (m.balanced ? "" : " — outside tolerance"),
      "raw material " + money(m.inputCostPerKg) + " per input kg",
      "net batch cost " + money(m.netCostMinor)
    ];
    byId("preview-sub").textContent = parts.join(" · ");
  }

  byId("add-input").addEventListener("click", function () { addInputRow(); });
  byId("add-loss").addEventListener("click", function () { addLossRow(); });
  byId("new-batch").addEventListener("click", function () { flash(""); resetForm(null); });

  byId("suggest-code").addEventListener("click", function () {
    var words = byId("b-product").value.trim().split(/\s+/).filter(Boolean);
    var prefix = words.map(function (w) { return w.charAt(0); }).join("").replace(/[^A-Za-z0-9]/g, "").slice(0, 3) || "B";
    api("GET", "/api/next-code" + query({ prefix: prefix, date: byId("b-date").value }))
      .then(function (r) { byId("b-code").value = r.code; })
      .catch(fail);
  });

  byId("batch-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var body = {
      code: byId("b-code").value, product: byId("b-product").value, date: byId("b-date").value,
      note: byId("b-note").value, inputs: readRows("inputs"), losses: readRows("losses"),
      outputKg: byId("b-output").value, processCost: byId("b-overhead").value
    };
    api("PUT", "/api/batch", body).then(function (saved) {
      return load().then(function () {
        flash("Saved batch " + saved.code + ".", "ok");
        resetForm(state.batches.filter(function (x) { return x.code === saved.code; })[0]);
      });
    }).catch(fail);
  });

  /* ---------- batches table ---------- */

  function renderBatches() {
    var body = byId("batch-table").tBodies[0];
    clear(body);
    byId("batch-empty").hidden = state.batches.length > 0;
    state.batches.forEach(function (b) {
      var m = b.metrics;
      var tr = el("tr", m.balanced ? "" : "off");
      cell(tr, b.code, "mono");
      cell(tr, b.date);
      cell(tr, b.product);
      cell(tr, kg(m.inputGrams), "num");
      cell(tr, kg(m.outputGrams), "num");
      cell(tr, pct(m.yieldBP), "num");
      var un = cell(tr, pct(m.unaccountedBP), "num");
      if (!m.balanced) un.title = "Outside your mass-balance tolerance";
      cell(tr, m.outputGrams > 0 ? money(m.costPerKgMinor) : "—", "num");
      var acts = cell(tr, "", "acts");
      var edit = el("button", "rowbtn", "Edit");
      edit.type = "button";
      edit.addEventListener("click", function () { flash(""); resetForm(b); showTab("log"); });
      var del = el("button", "rowbtn danger", "Delete");
      del.type = "button";
      del.addEventListener("click", function () {
        if (!window.confirm("Delete batch " + b.code + "? This cannot be undone.")) return;
        api("DELETE", "/api/batch" + query({ code: b.code }))
          .then(function () { return load(); })
          .then(function () { flash("Deleted batch " + b.code + ".", "ok"); })
          .catch(fail);
      });
      acts.appendChild(edit);
      acts.appendChild(document.createTextNode(" "));
      acts.appendChild(del);
      body.appendChild(tr);
    });
  }

  /* ---------- products & consistency ---------- */

  var openProduct = null;

  function renderProducts() {
    var body = byId("product-table").tBodies[0];
    clear(body);
    byId("product-empty").hidden = state.products.length > 0;
    state.products.forEach(function (p) {
      var tr = el("tr", p.product === openProduct ? "picked" : "");
      cell(tr, p.product);
      cell(tr, p.batches, "num");
      cell(tr, kg(p.inputGrams), "num");
      cell(tr, kg(p.outputGrams), "num");
      cell(tr, pct(p.yieldBP), "num");
      cell(tr, p.targetBP ? pct(p.targetBP) : "—", "num");
      cell(tr, p.outputGrams > 0 ? money(p.costPerKgMinor) : "—", "num");
      cell(tr, p.lastDate);
      var acts = cell(tr, "", "acts");
      var b = el("button", "rowbtn", "Consistency");
      b.type = "button";
      b.addEventListener("click", function () { showReport(p.product); });
      acts.appendChild(b);
      body.appendChild(tr);
    });
    if (openProduct && state.products.some(function (p) { return p.product === openProduct; })) showReport(openProduct);
    else byId("report").hidden = true;
  }

  function tile(box, label, value) {
    var c = el("div", "c");
    c.appendChild(el("div", "n", value));
    c.appendChild(el("div", "l", label));
    box.appendChild(c);
  }

  function showReport(name) {
    api("GET", "/api/product" + query({ name: name })).then(function (r) {
      openProduct = r.product;
      document.querySelectorAll("#product-table tbody tr").forEach(function (tr) {
        tr.className = tr.cells[0].textContent === r.product ? "picked" : "";
      });
      byId("report").hidden = false;
      byId("report-title").textContent = r.product + " — " + r.batches + (r.batches === 1 ? " batch" : " batches");
      var counts = byId("report-counts");
      clear(counts);
      tile(counts, "weighted yield", pct(r.weightedYieldBP));
      tile(counts, "yield range", pct(r.minYieldBP) + " – " + pct(r.maxYieldBP));
      tile(counts, "spread (σ)", r.batches > 1 ? grouped(Math.round(r.stdDevBP), 2) + " pts" : "—");
      tile(counts, "cost / finished kg", money(r.costPerKgMinor));
      tile(counts, "cost range", r.minCostPerKg ? money(r.minCostPerKg) + " – " + money(r.maxCostPerKg) : "—");

      var sb = byId("stage-table").tBodies[0];
      clear(sb);
      r.stages.forEach(function (s) {
        var tr = el("tr");
        cell(tr, s.stage);
        cell(tr, kg(s.grams), "num");
        cell(tr, pct(s.shareBP), "num");
        cell(tr, s.batches + " of " + r.batches, "num");
        sb.appendChild(tr);
      });
      var un = el("tr", "sub");
      cell(un, "Unaccounted (input − losses − output)");
      cell(un, kg(r.unaccountedGrams), "num");
      cell(un, pct(r.unaccountedBP), "num");
      cell(un, "", "num");
      sb.appendChild(un);

      var cb = byId("consistency-table").tBodies[0];
      clear(cb);
      r.rows.forEach(function (row) {
        var tr = el("tr", row.flags.length ? "off" : "");
        cell(tr, row.code, "mono");
        cell(tr, row.date);
        cell(tr, pct(row.yieldBP), "num");
        cell(tr, r.batches >= 3 ? row.z.toFixed(2) : "—", "num");
        cell(tr, row.outputGrams > 0 ? money(row.costPerKgMinor) : "—", "num");
        var f = cell(tr, "");
        if (!row.flags.length) f.appendChild(el("span", "chip ok", "in line"));
        row.flags.forEach(function (text) { f.appendChild(el("span", "chip", text)); });
        cb.appendChild(tr);
      });
    }).catch(fail);
  }

  /* ---------- price ---------- */

  function renderPriceProducts() {
    var select = byId("p-product");
    var keep = select.value;
    clear(select);
    state.products.forEach(function (p) {
      var o = el("option", null, p.product);
      o.value = p.product;
      select.appendChild(o);
    });
    if (keep) select.value = keep;
  }

  byId("price-form").addEventListener("submit", function (e) {
    e.preventDefault();
    if (!byId("p-product").value) { flash("Log a batch first: there is no product to price.", "bad"); return; }
    api("GET", "/api/price" + query({
      product: byId("p-product").value, last: byId("p-last").value, margin: byId("p-margin").value,
      packG: byId("p-pack").value, current: byId("p-current").value
    })).then(function (q) {
      flash("");
      byId("price-out").hidden = false;
      var perPack = q.packGrams > 0;
      byId("price-k").textContent = perPack
        ? "Price a " + grouped(q.packGrams, 0) + " g pack at, before tax"
        : "Price a kilogram at, before tax";
      byId("price-v").textContent = money(perPack ? q.packPriceMinor : q.pricePerKgMinor);
      byId("price-sub").textContent = "for a " + pct(q.marginBP) + " margin, from " + q.batchesUsed +
        (q.batchesUsed === 1 ? " batch" : " batches") + " made " + q.fromDate + " to " + q.toDate;
      var body = byId("price-table").tBodies[0];
      clear(body);
      function line(k, v, cls) { var tr = el("tr", cls); cell(tr, k); cell(tr, v, "num"); body.appendChild(tr); }
      line("Finished output in those batches", kg(q.outputGrams) + " kg");
      line("Their net cost", money(q.netCostMinor));
      line("Cost per finished kg (weighted)", money(q.costPerKgMinor));
      line("Dearest single batch, per kg", money(q.worstCostPerKg));
      line("Price per kg at " + pct(q.marginBP) + " margin", money(q.pricePerKgMinor));
      if (perPack) {
        line("Cost of a " + grouped(q.packGrams, 0) + " g pack", money(q.packCostMinor));
        line("Price of a " + grouped(q.packGrams, 0) + " g pack", money(q.packPriceMinor), "total");
        if (q.currentPackMinor > 0) {
          line("At today's " + money(q.currentPackMinor) + ", profit per pack", money(q.currentProfitPack));
          line("…which is a margin of", pct(q.currentMarginBP), q.currentMarginBP < q.marginBP ? "total" : "");
        }
      }
    }).catch(fail);
  });

  /* ---------- trace ---------- */

  byId("trace-form").addEventListener("submit", function (e) {
    e.preventDefault();
    api("GET", "/api/trace" + query({ lot: byId("t-lot").value })).then(function (t) {
      flash("");
      byId("trace-out").hidden = false;
      var counts = byId("trace-counts");
      clear(counts);
      var codes = {};
      t.hits.forEach(function (h) { codes[h.code] = true; });
      tile(counts, "batches", Object.keys(codes).length);
      tile(counts, "lot used, kg", kg(t.usedGrams));
      tile(counts, "finished output that may carry it, kg", kg(t.outputGrams));
      var body = byId("trace-table").tBodies[0];
      clear(body);
      if (!t.hits.length) {
        var tr = el("tr");
        var td = cell(tr, "No batch on the ledger used lot " + t.lot + ".");
        td.colSpan = 6;
        body.appendChild(tr);
      }
      t.hits.forEach(function (h) {
        var tr = el("tr");
        cell(tr, h.code, "mono");
        cell(tr, h.date);
        cell(tr, h.product);
        cell(tr, h.material);
        cell(tr, kg(h.grams), "num");
        cell(tr, kg(h.outputGrams), "num");
        body.appendChild(tr);
      });
    }).catch(fail);
  });

  /* ---------- settings ---------- */

  function addTargetRow(product, yieldPct) {
    var tr = el("tr");
    var a = el("td"), b = el("td", "num");
    var p = textInput(product, "Target product");
    p.setAttribute("data-k", "product");
    p.setAttribute("list", "product-list");
    var y = textInput(yieldPct, "Target yield percent", true);
    y.setAttribute("data-k", "yieldPct");
    a.appendChild(p);
    b.appendChild(y);
    tr.appendChild(a);
    tr.appendChild(b);
    tr.appendChild(removeButton(tr, "Remove target"));
    byId("targets").tBodies[0].appendChild(tr);
  }

  function renderSettings() {
    var s = state.settings;
    byId("s-market").value = s.market;
    byId("s-tol").value = plain(s.toleranceBP, 2);
    byId("s-sigma").value = plain(s.sigmaTenths, 1);
    clear(byId("targets").tBodies[0]);
    s.targets.forEach(function (t) { addTargetRow(t.product, plain(t.yieldBP, 2)); });
    if (!s.targets.length) addTargetRow("", "");
  }

  byId("add-target").addEventListener("click", function () { addTargetRow("", ""); });

  byId("settings-form").addEventListener("submit", function (e) {
    e.preventDefault();
    api("PUT", "/api/settings", {
      market: byId("s-market").value, tolerancePct: byId("s-tol").value,
      sigma: byId("s-sigma").value, targets: readRows("targets")
    }).then(function (s) {
      state = s;
      render();
      flash("Settings saved.", "ok");
    }).catch(fail);
  });

  /* ---------- start ---------- */

  load().then(function () { resetForm(null); }).catch(fail);
})();
