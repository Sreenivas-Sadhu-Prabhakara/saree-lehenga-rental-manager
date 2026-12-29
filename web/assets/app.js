/* Saree & Lehenga Rental Manager — UI logic. Talks only to /api on the same
   loopback origin; no outbound request. The server owns every rule: money is
   parsed and formatted there, clashes are decided there, and this file renders
   what it is told and sends back what was typed. */
(function () {
  "use strict";

  var state = null;
  var retBookingId = null;

  var $ = function (id) { return document.getElementById(id); };
  function el(tag, cls, text) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (text != null) e.textContent = text;
    return e;
  }
  function clear(node) { while (node.firstChild) node.removeChild(node.firstChild); }

  function sym(cur) { return cur === "PHP" ? "\u20B1" : "\u20B9"; }
  function money(display, cur) { return sym(cur) + display; }

  // one normalisation, matching the server's NormKey, for look-alike warnings
  function normKey(s) { return (s || "").toLowerCase().replace(/[^a-z0-9]+/g, ""); }

  function flash(msg, level) {
    var f = $("flash");
    f.textContent = msg;
    f.hidden = false;
    if (level) f.setAttribute("data-level", level); else f.removeAttribute("data-level");
    if (level === "ok") setTimeout(function () { f.hidden = true; }, 4000);
  }

  function api(method, path, body) {
    var opts = { method: method, headers: { "Content-Type": "application/json" } };
    if (body != null) opts.body = JSON.stringify(body);
    return fetch(path, opts).then(function (r) {
      return r.json().then(function (data) {
        return { ok: r.ok, status: r.status, data: data };
      });
    });
  }

  function load() {
    return fetch("api/state").then(function (r) { return r.json(); }).then(function (s) {
      state = s;
      render();
    }).catch(function (e) {
      flash("Could not load the register: " + e.message, "bad");
    });
  }

  // ---------- rendering ----------

  function render() {
    $("data-file").textContent = state.dataFile;
    $("data-file-full").textContent = state.dataFile;
    renderIntegrity();
    fillPieceSelects();
    renderBoard();
    renderBookings();
    renderPieces();
    renderDeposits();
    renderSettingsForm();
    applyCurrencySymbols();
  }

  function renderIntegrity() {
    var box = $("integrity-flash");
    if (state.integrity && !state.integrity.ok) {
      box.hidden = false;
      box.setAttribute("data-level", "bad");
      box.textContent = "Register integrity: " + state.integrity.message +
        " (entry " + state.integrity.brokenAt + "). The data file has been changed outside this tool; restore your backup.";
    } else {
      box.hidden = true;
    }
  }

  function applyCurrencySymbols() {
    var cur = state.settings.currency;
    ["bk-rental-cur", "bk-deposit-cur", "p-value-cur", "p-deposit-cur"].forEach(function (id) {
      var n = $(id); if (n) n.textContent = sym(cur);
    });
  }

  function fillPieceSelects() {
    var cur = state.settings.currency;
    [["chk-piece", true], ["bk-piece", false]].forEach(function (pair) {
      var sel = $(pair[0]);
      var prev = sel.value;
      clear(sel);
      if (pair[1]) {
        var any = el("option", null, "— choose a piece —");
        any.value = "";
        sel.appendChild(any);
      } else {
        var pick = el("option", null, "— choose a piece —");
        pick.value = "";
        sel.appendChild(pick);
      }
      state.pieces.forEach(function (p) {
        if (p.retired) return;
        var o = el("option", null, p.id + " — " + p.name);
        o.value = p.id;
        sel.appendChild(o);
      });
      if (prev) sel.value = prev;
    });
  }

  var STATUS_CLASS = { overdue: "red", out: "amber", cleaning: "amber", free: "green", retired: "grey" };
  var STATUS_LABEL = { overdue: "Overdue", out: "Out", cleaning: "Cleaning", free: "Free", retired: "Retired" };

  function renderBoard() {
    var wrap = $("board-rows");
    clear(wrap);
    var counts = { overdue: 0, out: 0, cleaning: 0, free: 0, retired: 0 };
    var active = state.pieces.filter(function (p) { return true; });
    $("board-empty").hidden = state.pieces.length > 0;

    // Build board from pieces + their current status via a fresh fetch would be
    // ideal, but state already carries what we need except computed status, so
    // ask the server for the board (authoritative).
    fetch("api/board").then(function (r) { return r.json(); }).then(function (b) {
      clear(wrap);
      b.rows.forEach(function (row) { counts[row.status] = (counts[row.status] || 0) + 1; });
      renderCounts(counts);
      b.rows.forEach(function (row) {
        var cls = STATUS_CLASS[row.status] || "grey";
        var card = el("div", "rec " + cls);
        var head = el("div", "head");
        head.appendChild(el("span", "title2", row.piece.name || row.piece.id));
        head.appendChild(el("span", "idtag", row.piece.id));
        var chip = el("span", "chip " + cls, STATUS_LABEL[row.status] || row.status);
        head.appendChild(chip);
        card.appendChild(head);

        var dl = document.createElement("dl");
        if (row.current) {
          dl.appendChild(kv("With", row.current.customer || "—"));
          dl.appendChild(kv("Detail", row.current.reason || ""));
        }
        if (row.nextOut) {
          dl.appendChild(kv("Next out", row.nextOut + (row.nextCustomer ? " · " + row.nextCustomer : "")));
        }
        if (row.piece.category) dl.appendChild(kv("Category", row.piece.category));
        if (row.piece.color || row.piece.size) dl.appendChild(kv("Details", [row.piece.color, row.piece.size].filter(Boolean).join(" · ")));
        card.appendChild(dl);
        wrap.appendChild(card);
      });
    });
    void active;
  }

  function renderCounts(counts) {
    var strip = $("board-counts");
    clear(strip);
    [["overdue", "Overdue", "red"], ["out", "Out", "amber"], ["cleaning", "Cleaning", "amber"], ["free", "Free", "green"], ["retired", "Retired", "grey"]].forEach(function (c) {
      var box = el("div", "c " + c[2]);
      box.appendChild(el("div", "n", String(counts[c[0]] || 0)));
      box.appendChild(el("div", "l", c[1]));
      strip.appendChild(box);
    });
  }

  function kv(k, v) {
    var d = document.createElement("div");
    d.appendChild(el("dt", null, k));
    var dd = el("dd", null, v);
    d.appendChild(dd);
    return d;
  }
  function kvMoney(k, v) {
    var d = document.createElement("div");
    d.appendChild(el("dt", null, k));
    d.appendChild(el("dd", "money", v));
    return d;
  }

  function renderBookings() {
    var wrap = $("bookings-rows");
    clear(wrap);
    var filter = $("bk-filter").value;
    var shown = state.bookings.filter(function (b) {
      if (filter === "all") return true;
      if (filter === "open") return b.status === "active" || b.status === "overdue";
      return b.status === filter;
    });
    $("bookings-empty").hidden = shown.length > 0;

    // sort: overdue first, then active by out date, then others
    var rank = { overdue: 0, active: 1, returned: 2, cancelled: 3 };
    shown.sort(function (a, b) {
      if (rank[a.status] !== rank[b.status]) return rank[a.status] - rank[b.status];
      return a.outDate < b.outDate ? -1 : 1;
    });

    shown.forEach(function (b) {
      var cls = b.status === "overdue" ? "red" : b.status === "active" ? "amber" : b.status === "returned" ? "green" : "grey";
      var card = el("div", "rec " + cls);
      var head = el("div", "head");
      head.appendChild(el("span", "title2", b.customer));
      head.appendChild(el("span", "idtag", b.id + " · " + b.pieceId));
      head.appendChild(el("span", "chip " + cls, b.status.charAt(0).toUpperCase() + b.status.slice(1)));
      card.appendChild(head);

      var dl = document.createElement("dl");
      dl.appendChild(kv("Out", b.outDate));
      dl.appendChild(kv("Return due", b.returnDue));
      if (b.return) dl.appendChild(kv("Returned", b.returnedOn || b.return.returnedOn));
      dl.appendChild(kvMoney("Rental", money(b.rentalDisplay, b.currency || state.settings.currency)));
      dl.appendChild(kvMoney("Deposit", money(b.depositDisplay, b.currency || state.settings.currency)));
      if (b.payMethod) dl.appendChild(kv("Paid by", b.payMethod));
      if (b.phone) dl.appendChild(kv("Phone", b.phone));
      card.appendChild(dl);

      if (b.settlement) card.appendChild(settlementTable(b.settlement));
      if (b.notes) card.appendChild(el("p", "notes2", b.notes));

      // look-alike customer warning (same spelling, different case/spacing elsewhere)
      var lk = lookAlikeCustomers(b);
      if (lk.length) card.appendChild(el("p", "lookalike", "Look-alike customer name(s) on other bookings: " + lk.join(", ") + " — check these are the same person or not."));

      if (b.status === "active" || b.status === "overdue") {
        var acts = el("div", "acts");
        var ret = el("button", null, "Record return"); ret.type = "button";
        ret.onclick = function () { openReturn(b); };
        var can = el("button", "danger", "Cancel booking"); can.type = "button";
        can.onclick = function () { cancelBooking(b); };
        acts.appendChild(ret); acts.appendChild(can);
        card.appendChild(acts);
      }
      wrap.appendChild(card);
    });
  }

  function lookAlikeCustomers(b) {
    var key = normKey(b.customer);
    var seen = {};
    state.bookings.forEach(function (o) {
      if (o.id === b.id) return;
      if (normKey(o.customer) === key && o.customer !== b.customer) seen[o.customer] = true;
    });
    return Object.keys(seen);
  }

  function settlementTable(s) {
    var t = el("table", "breakdown");
    var body = document.createElement("tbody");
    function row(k, v, cls) {
      var tr = document.createElement("tr");
      if (cls) tr.className = cls;
      tr.appendChild(el("td", null, k));
      tr.appendChild(el("td", "num", v));
      body.appendChild(tr);
    }
    var cur = s.currency;
    row("Deposit held", money(fmt(s.depositMinor), cur));
    if (s.lateFeeMinor) row("Less late fee", "\u2212" + money(fmt(s.lateFeeMinor), cur));
    if (s.damageMinor) row("Less damage", "\u2212" + money(fmt(s.damageMinor), cur));
    if (s.extraCleanMinor) row("Less extra cleaning", "\u2212" + money(fmt(s.extraCleanMinor), cur));
    row("Refund to customer", money(fmt(s.refundMinor), cur), "total");
    if (s.shortfallMinor) row("Still to collect", money(fmt(s.shortfallMinor), cur), "short");
    t.appendChild(body);
    return t;
  }

  // display-only minor-unit format (server strings are authoritative; this is
  // only for figures that arrive as integers in a settlement)
  function fmt(minor) {
    var cur = state.settings.currency;
    var neg = minor < 0; if (neg) minor = -minor;
    var whole = Math.floor(minor / 100), cents = minor % 100;
    var s = String(whole), out;
    if (cur === "INR") {
      var last3 = s.slice(-3), rest = s.slice(0, -3), parts = [];
      while (rest.length > 2) { parts.unshift(rest.slice(-2)); rest = rest.slice(0, -2); }
      if (rest) parts.unshift(rest);
      out = (parts.length ? parts.join(",") + "," : "") + last3;
    } else {
      out = s.replace(/\B(?=(\d{3})+(?!\d))/g, ",");
    }
    return (neg ? "-" : "") + out + "." + (cents < 10 ? "0" + cents : cents);
  }

  function renderPieces() {
    var wrap = $("pieces-rows");
    clear(wrap);
    $("pieces-empty").hidden = state.pieces.length > 0;
    state.pieces.forEach(function (p) {
      var card = el("div", "rec " + (p.retired ? "grey" : "green"));
      var head = el("div", "head");
      head.appendChild(el("span", "title2", p.name || p.id));
      head.appendChild(el("span", "idtag", p.id));
      if (p.retired) head.appendChild(el("span", "chip grey", "Retired"));
      card.appendChild(head);
      var dl = document.createElement("dl");
      if (p.category) dl.appendChild(kv("Category", p.category));
      if (p.size) dl.appendChild(kv("Size", p.size));
      if (p.color) dl.appendChild(kv("Colour", p.color));
      dl.appendChild(kv("Cleaning days", String(p.cleaningDays)));
      if (p.valueMinor) dl.appendChild(kvMoney("Value", money(p.valueDisplay, state.settings.currency)));
      dl.appendChild(kvMoney("Suggested deposit", money(p.depositDisplay, state.settings.currency)));
      card.appendChild(dl);
      if (p.notes) card.appendChild(el("p", "notes2", p.notes));
      if (!p.retired) {
        var acts = el("div", "acts");
        var edit = el("button", null, "Edit"); edit.type = "button";
        edit.onclick = function () { fillPieceForm(p); };
        var ret = el("button", "danger", "Retire"); ret.type = "button";
        ret.onclick = function () { retirePiece(p); };
        acts.appendChild(edit); acts.appendChild(ret);
        card.appendChild(acts);
      }
      wrap.appendChild(card);
    });
  }

  function renderDeposits() {
    var cur = state.custody.currency || state.settings.currency;
    $("custody-total").textContent = money(fmt(state.custody.totalMinor), cur);
    $("custody-sub").textContent = state.custody.lines.length + " booking(s) with a deposit out.";
    var wrap = $("custody-rows");
    clear(wrap);
    $("custody-empty").hidden = state.custody.lines.length > 0;
    state.custody.lines.forEach(function (ln) {
      var card = el("div", "rec amber");
      var head = el("div", "head");
      head.appendChild(el("span", "title2", ln.customer));
      head.appendChild(el("span", "idtag", ln.bookingId + " · " + ln.pieceId));
      card.appendChild(head);
      var dl = document.createElement("dl");
      dl.appendChild(kvMoney("Deposit held", money(fmt(ln.minor), ln.currency)));
      card.appendChild(dl);
      wrap.appendChild(card);
    });

    var settled = state.bookings.filter(function (b) { return b.settlement; });
    var swrap = $("settled-rows");
    clear(swrap);
    $("settled-empty").hidden = settled.length > 0;
    settled.forEach(function (b) {
      var card = el("div", "rec green");
      var head = el("div", "head");
      head.appendChild(el("span", "title2", b.customer));
      head.appendChild(el("span", "idtag", b.id + " · " + b.pieceId));
      card.appendChild(head);
      card.appendChild(el("p", "notes2", b.settlement.note));
      card.appendChild(settlementTable(b.settlement));
      swrap.appendChild(card);
    });
  }

  function renderSettingsForm() {
    var s = state.settings;
    $("s-shop").value = s.shop || "";
    $("s-market").value = s.market || "IN";
    $("s-currency").value = s.currency || "INR";
    $("s-clean").value = s.defaultCleaningDays;
    $("s-deposit").value = state.defaultDepositDisplay;
    $("s-tax").value = s.taxNote || "";
    $("tax-note-ph").hidden = s.market !== "PH";
  }

  // ---------- availability checker ----------

  function runChecker() {
    var piece = $("chk-piece").value, from = $("chk-from").value, to = $("chk-to").value;
    var ans = $("chk-answer");
    clear(ans);
    if (!piece) { flash("Choose a piece to check.", "bad"); return; }
    var url = "api/availability?pieceId=" + encodeURIComponent(piece) + "&from=" + from + "&to=" + to;
    fetch(url).then(function (r) { return r.json(); }).then(function (av) {
      ans.appendChild(availabilityBox(av));
    });
  }

  function availabilityBox(av) {
    var box;
    if (!av.known) {
      box = el("div", "verdict unknown");
      box.appendChild(el("div", "v", "Not in the register"));
      box.appendChild(el("div", "sub", av.message));
      return box;
    }
    if (av.free) {
      box = el("div", "verdict yes");
      box.appendChild(el("div", "v", "Free"));
      box.appendChild(el("div", "sub", av.message));
      return box;
    }
    box = el("div", "verdict no");
    box.appendChild(el("div", "v", av.retired ? "Retired" : "Not free"));
    box.appendChild(el("div", "sub", av.message));
    if (av.clashes && av.clashes.length) {
      var ul = document.createElement("ul");
      av.clashes.forEach(function (c) {
        var li = document.createElement("li");
        li.appendChild(el("span", "who2", c.customer + " (" + c.bookingId + ")"));
        li.appendChild(document.createTextNode(" — " + c.reason));
        ul.appendChild(li);
      });
      box.appendChild(ul);
    }
    return box;
  }

  // live preview inside the new-booking form
  function previewBooking() {
    var piece = $("bk-piece").value, from = $("bk-out").value, to = $("bk-due").value;
    var box = $("bk-availability");
    clear(box);
    if (!piece || !from || !to) return;
    var clean = parseInt($("bk-clean").value || "0", 10);
    var url = "api/availability?pieceId=" + encodeURIComponent(piece) + "&from=" + from + "&to=" + to +
      "&cleaning=" + (clean >= 0 ? clean : 0);
    fetch(url).then(function (r) { return r.json(); }).then(function (av) {
      clear(box);
      box.appendChild(availabilityBox(av));
    });
  }

  // when the chosen piece changes, pull its default deposit and cleaning days
  function onBookingPieceChange() {
    var id = $("bk-piece").value;
    var p = state.pieces.filter(function (x) { return x.id === id; })[0];
    if (p) {
      $("bk-deposit").value = p.depositDisplay && p.depositMinor ? p.depositDisplay : "";
      $("bk-clean").value = p.cleaningDays;
    }
    previewBooking();
  }

  // ---------- writes ----------

  function submitBooking(e) {
    e.preventDefault();
    var body = {
      pieceId: $("bk-piece").value,
      customer: $("bk-customer").value,
      outDate: $("bk-out").value,
      returnDue: $("bk-due").value,
      rentalFee: $("bk-rental").value,
      deposit: $("bk-deposit").value,
      cleaningDays: parseInt($("bk-clean").value || "0", 10),
      payMethod: $("bk-pay").value,
      phone: $("bk-phone").value,
      notes: $("bk-notes").value
    };
    api("POST", "api/booking", body).then(function (res) {
      if (res.status === 409) {
        clear($("bk-availability"));
        $("bk-availability").appendChild(availabilityBox(res.data.availability));
        flash("That piece is not free for those dates — the booking was not made.", "bad");
        return;
      }
      if (!res.ok) { flash(res.data.error || "Could not save the booking.", "bad"); return; }
      $("booking-form").reset();
      clear($("bk-availability"));
      flash("Booking " + res.data.entry.booking.id + " saved.", "ok");
      load().then(function () { showTab("bookings"); });
    });
  }

  function submitPiece(e) {
    e.preventDefault();
    var body = {
      id: $("p-id").value, name: $("p-name").value, category: $("p-cat").value,
      size: $("p-size").value, color: $("p-color").value, value: $("p-value").value,
      deposit: $("p-deposit").value, cleaningDays: parseInt($("p-clean").value || "0", 10),
      notes: $("p-notes").value
    };
    api("POST", "api/piece", body).then(function (res) {
      if (!res.ok) { flash(res.data.error || "Could not save the piece.", "bad"); return; }
      $("piece-form").reset();
      flash("Piece " + body.id + " saved.", "ok");
      load();
    });
  }

  function fillPieceForm(p) {
    $("p-id").value = p.id; $("p-name").value = p.name; $("p-cat").value = p.category || "saree";
    $("p-size").value = p.size || ""; $("p-color").value = p.color || "";
    $("p-value").value = p.valueMinor ? p.valueDisplay : "";
    $("p-deposit").value = p.depositMinor ? p.depositDisplay : "";
    $("p-clean").value = p.cleaningDays; $("p-notes").value = p.notes || "";
    showTab("pieces");
    $("p-id").scrollIntoView({ block: "center" });
  }

  function retirePiece(p) {
    if (!window.confirm("Retire " + p.id + " from the fleet? This is recorded as a new entry; it does not erase its history.")) return;
    api("POST", "api/retire", { pieceId: p.id }).then(function (res) {
      if (!res.ok) { flash(res.data.error || "Could not retire the piece.", "bad"); return; }
      flash(p.id + " retired.", "ok");
      load();
    });
  }

  function cancelBooking(b) {
    if (!window.confirm("Cancel booking " + b.id + " for " + b.customer + "?")) return;
    api("POST", "api/cancel", { bookingId: b.id }).then(function (res) {
      if (!res.ok) { flash(res.data.error || "Could not cancel.", "bad"); return; }
      flash("Booking " + b.id + " cancelled.", "ok");
      load();
    });
  }

  // ---------- return flow ----------

  function openReturn(b) {
    retBookingId = b.id;
    $("return-box").hidden = false;
    $("return-for").textContent = "Booking " + b.id + " — " + b.customer + ", " + b.pieceId +
      " (out " + b.outDate + ", due " + b.returnDue + ", deposit " + money(b.depositDisplay, b.currency || state.settings.currency) + ")";
    $("ret-date").value = state.today;
    $("ret-cond").value = "good";
    $("ret-late").value = ""; $("ret-damage").value = ""; $("ret-clean").value = ""; $("ret-notes").value = "";
    clear($("ret-preview"));
    $("return-box").scrollIntoView({ block: "center" });
    previewReturn();
  }

  function previewReturn() {
    if (!retBookingId) return;
    var url = "api/settle-preview?bookingId=" + encodeURIComponent(retBookingId) +
      "&returnedOn=" + $("ret-date").value +
      "&late=" + encodeURIComponent($("ret-late").value) +
      "&damage=" + encodeURIComponent($("ret-damage").value) +
      "&extraClean=" + encodeURIComponent($("ret-clean").value);
    fetch(url).then(function (r) { return r.json().then(function (d) { return { ok: r.ok, d: d }; }); }).then(function (res) {
      var box = $("ret-preview");
      clear(box);
      if (!res.ok) { box.appendChild(el("p", "lookalike", res.d.error || "Check the figures.")); return; }
      var p = el("p", "hint", res.d.note);
      box.appendChild(p);
      box.appendChild(settlementTable(res.d));
    });
  }

  function saveReturn() {
    if (!retBookingId) return;
    var body = {
      bookingId: retBookingId, returnedOn: $("ret-date").value, condition: $("ret-cond").value,
      lateFee: $("ret-late").value, damage: $("ret-damage").value, extraClean: $("ret-clean").value,
      notes: $("ret-notes").value
    };
    api("POST", "api/return", body).then(function (res) {
      if (!res.ok) { flash(res.data.error || "Could not record the return.", "bad"); return; }
      flash("Return recorded for " + retBookingId + ".", "ok");
      retBookingId = null;
      $("return-box").hidden = true;
      load();
    });
  }

  function verify() {
    fetch("api/verify").then(function (r) { return r.json(); }).then(function (iv) {
      var box = $("verify-answer");
      clear(box);
      var v = el("div", "verdict " + (iv.ok ? "yes" : "no"));
      v.appendChild(el("div", "v", iv.ok ? "Intact" : "Broken at entry " + iv.brokenAt));
      v.appendChild(el("div", "sub", iv.message + " (" + iv.entries + " entries checked)"));
      box.appendChild(v);
    });
  }

  function saveSettings(e) {
    e.preventDefault();
    var body = {
      shop: $("s-shop").value, market: $("s-market").value, currency: $("s-currency").value,
      defaultCleaningDays: parseInt($("s-clean").value || "0", 10), defaultDeposit: $("s-deposit").value,
      taxNote: $("s-tax").value
    };
    api("PUT", "api/settings", body).then(function (res) {
      if (!res.ok) { flash(res.data.error || "Could not save settings.", "bad"); return; }
      state = res.data;
      render();
      flash("Settings saved.", "ok");
    });
  }

  // ---------- tabs ----------

  function showTab(name) {
    document.querySelectorAll(".tabs [data-tab]").forEach(function (b) {
      var on = b.getAttribute("data-tab") === name;
      b.setAttribute("aria-pressed", on ? "true" : "false");
    });
    ["board", "bookings", "newbooking", "pieces", "deposits", "data"].forEach(function (p) {
      $("panel-" + p).hidden = p !== name;
    });
  }

  // ---------- wiring ----------

  function boot() {
    document.querySelectorAll(".tabs [data-tab]").forEach(function (b) {
      b.addEventListener("click", function () { showTab(b.getAttribute("data-tab")); });
    });
    $("chk-run").addEventListener("click", runChecker);
    $("bk-filter").addEventListener("change", renderBookings);
    $("bookings-print").addEventListener("click", function () { window.print(); });
    $("booking-form").addEventListener("submit", submitBooking);
    $("bk-piece").addEventListener("change", onBookingPieceChange);
    ["bk-out", "bk-due"].forEach(function (id) { $(id).addEventListener("change", previewBooking); });
    $("piece-form").addEventListener("submit", submitPiece);
    $("ret-save").addEventListener("click", saveReturn);
    $("ret-cancel").addEventListener("click", function () { $("return-box").hidden = true; retBookingId = null; });
    ["ret-date", "ret-late", "ret-damage", "ret-clean"].forEach(function (id) {
      $(id).addEventListener("change", previewReturn);
      $(id).addEventListener("input", previewReturn);
    });
    $("verify-run").addEventListener("click", verify);
    $("settings-form").addEventListener("submit", saveSettings);
    load();
  }

  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", boot);
  else boot();
})();
