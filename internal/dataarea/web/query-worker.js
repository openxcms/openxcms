// FiveQL's in-memory SQLite runtime. One database per run, with no connections
// or stored results. Only the report API's authorized listing enters the worker.
"use strict";
importScripts("sql-asm.js");
onmessage = async ({data: {table, fields, rows, sql}}) => {
  try {
    const SQLite = await initSqlJs();
    const db = new SQLite.Database();
    const quote = name => '"' + name.replaceAll('"', '""') + '"';
    db.run("CREATE TABLE " + quote(table) + " (" + fields.map(quote).join(",") + ")");
    const insert = db.prepare("INSERT INTO " + quote(table) + " VALUES (" + fields.map(() => "?").join(",") + ")");
    db.run("BEGIN");
    for (const row of rows) insert.run(fields.map(key => row[key] ?? null));
    insert.free();
    db.run("COMMIT");
    db.run("PRAGMA query_only=ON");
    if (!/^select\s/i.test(sql.trim())) throw Error();
    const statements = db.iterateStatements(sql);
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
  } catch {
    postMessage(null);
  }
};
