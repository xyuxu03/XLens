const BASE = "/api";
const VERSION = "v1";
const SEGMENT = "orders";
const ORIGIN = "https://app.example.test";

fetch(`${BASE}/${VERSION}/users?limit=10`);
fetch(`${BASE}/${SEGMENT}/items`);
axios.post(BASE + "/items", { name: "app", price: 10 });
$.ajax({ url: BASE + "/legacy", type: "POST" });
$.post(BASE + "/notes", { title: "note", body: "text" });
xhr.open("PUT", `${ORIGIN}/settings/{id}`);

fetch(dynamicUrl);
fetch(runtimeBase + "/not-static");
axios.get(getURL);
fetch(BASE + "/method", { method: methodAtRuntime });

const DYNAMIC_PATH = `${runtimeBase}/api`;
