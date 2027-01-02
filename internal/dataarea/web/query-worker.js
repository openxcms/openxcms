// FiveQL's in-memory SQLite runtime. One database per run, with no connections
// or stored results. Only rows the API gave this viewer enter the worker.
"use strict";
importScripts("sql-wasm.js","statement.js");
onmessage = async ({data: {tables, sql, asOf, zone}}) => {
  try {
    const SQLite = await initSqlJs();
    const db = new SQLite.Database();
    // The court's present time, and the court's calendar day of an instant.
    // SQLite's own 'now' is this computer's clock, and it knows no time zones.
    const day = new Intl.DateTimeFormat("en-CA",{timeZone:zone,year:"numeric",month:"2-digit",day:"2-digit"});
    db.create_function("court_now",() => new Date(asOf).toISOString());
    db.create_function("court_date",value => value === null || /^\d{4}-\d\d-\d\d$/.test(value) ? value : day.format(new Date(value)));
    const quote = name => '"' + name.replaceAll('"', '""') + '"';
    // Lists, ranges and documents become their JSON text.
    const plain = value => value !== null && typeof value === "object" ? JSON.stringify(value) : value ?? null;
    db.run("BEGIN");
    for (const {name, fields, rows, keys = []} of tables) {
      db.run("CREATE TABLE " + quote(name) + " (" + fields.map(quote).join(",") + ")");
      const insert = db.prepare("INSERT INTO " + quote(name) + " VALUES (" + fields.map(() => "?").join(",") + ")");
      for (const row of rows) insert.run(fields.map(key => plain(row[key])));
      insert.free();
      keys.forEach((key,i) => db.run("CREATE INDEX " + quote(name + " key " + i) + " ON " + quote(name) + " (" + quote(key) + ")"));
    }
    db.run("COMMIT");
    const steps = statement.statements(sql), last = steps.pop();
    // SELECT … INTO name fills a temporary table that ends with this run.
    for (const step of steps) {
      const temp = statement.intoTable(step);
      if (!temp || !/^(select|with)\b/i.test(temp.text)) throw Error();
      db.run("CREATE TEMP TABLE " + quote(temp.name) + " AS " + temp.text);
    }
    db.run("PRAGMA query_only=ON");
    if (!/^(select|with)\b/i.test(last)) throw Error();
    const statements = db.iterateStatements(last);
    const query = statements.next().value;
    const names = query.getColumnNames();
    const values = [];
    let size = 0;
    while (query.step()) {
      const row = query.get();
      for (const cell of row) {
        if (cell instanceof Uint8Array) throw Error();
        size += String(cell).length;
      }
      if (values.length >= 10000 || size > 16000000) throw Error();
      values.push(row);
    }
    if (!statements.next().done) throw Error();
    postMessage({names, values});
  } catch (e) {
    // SQLite's own words, such as "no such column: x". They name parts of the
    // query, never a row, and stay on this page.
    postMessage({error:e.message || ""});
  }
};
