# Icon hunks — the five replacements

```diff
diff --git a/web/src/screens/books/run.tsx b/web/src/screens/books/run.tsx
index 3a5fb6d5..4120e4f6 100644
--- a/web/src/screens/books/run.tsx
+++ b/web/src/screens/books/run.tsx
@@ -848,7 +848,7 @@ function LaneRow(props: { cell: LaneCell; parentName: string }) {
             {node().name}
           </Text>
           <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, numberOfLines: 1, textOverflow: "ellipsis" }}>
-            {props.parentName ? `← ${props.parentName}` : node().kind === "captain" ? "队长" : "运行节点"}
+            {props.parentName ? `上级 ${props.parentName}` : node().kind === "captain" ? "队长" : "运行节点"}
           </Text>
           <Text
             testID={`run-depth-${node().id}`}
diff --git a/web/src/screens/settings.tsx b/web/src/screens/settings.tsx
index 1cfe3e56..eec936ce 100644
--- a/web/src/screens/settings.tsx
+++ b/web/src/screens/settings.tsx
@@ -4001,7 +4001,7 @@ function ProviderAddEndpointStep() {
               variant="link"
               size="sm"
               icon="external"
-              label={`${endpointHost(providerAddWebsite() ?? "")} ↗`}
+              label={endpointHost(providerAddWebsite() ?? "")}
               accessibilityLabel="打开服务商主页"
               onPress={() => {
                 const url = providerAddWebsite();
@@ -4016,7 +4016,8 @@ function ProviderAddEndpointStep() {
               variant="link"
               size="sm"
               icon="key"
-              label="获取密钥 ↗"
+              iconTrailing="external"
+              label="获取密钥"
               accessibilityLabel="打开获取密钥页面"
               onPress={() => {
                 const url = providerAddKeysUrl();
@@ -4226,7 +4227,8 @@ function ProviderAddCredentialStep() {
           variant="link"
           size="sm"
           icon="key"
-          label="获取密钥 ↗"
+          iconTrailing="external"
+          label="获取密钥"
           accessibilityLabel="打开获取密钥页面"
           onPress={() => {
             const url = providerAddKeysUrl();
```

# Gate proof

## origin/main
web/src/screens/settings.tsx:3998 symbol-icon-slot "\u0000 ↗" — a label/text/title/children value starts or ends with a symbol — the icon is the component's `icon`/`iconTrailing` slot, the copy is words
web/src/screens/settings.tsx:4013 symbol-icon-slot "获取密钥 ↗" — a label/text/title/children value starts or ends with a symbol — the icon is the component's `icon`/`iconTrailing` slot, the copy is words
web/src/screens/settings.tsx:4223 symbol-icon-slot "获取密钥 ↗" — a label/text/title/children value starts or ends with a symbol — the icon is the component's `icon`/`iconTrailing` slot, the copy is words
web/src/ui/icons.tsx:169 canvas-without-a11y <Canvas> without accessibilityElementsHidden — an Icon Canvas is decorative but does not say so — pass accessibilityElementsHidden so AT does not read an unnamed image
kit-icon-lint: 4 violation(s) in web/src/screens and web/App.tsx
exit=1

## this branch
kit-icon-lint: clean — web/src/screens and web/App.tsx draw no icon from a character
exit=0

## planted template literal (label={`${endpointHost()} ↗`})
web/src/screens/zz-icon-copy.tsx:4 symbol-icon-slot "\u0000 ↗" — a label/text/title/children value starts or ends with a symbol — the icon is the component's `icon`/`iconTrailing` slot, the copy is words
kit-icon-lint: 1 violation(s) in web/src/screens and web/App.tsx
exit=1

## a11y decision (`web/src/ui/icons.tsx`)
The Icon's Canvas sets `accessibilityElementsHidden`; the press target or
the surrounding text carries the accessible name. `canvas-without-a11y`
fails the module if the attribute is removed (self-test covers it).


## The exemption is scoped to its offset (review fix)
```
web/src/screens/zz-far.tsx:6 symbol-child "×" — a JSX child is a single symbol — icons come from the kit's Icon component (web/src/ui/icons.tsx), prose keeps its words
kit-icon-lint: 1 violation(s) in web/src/screens and web/App.tsx
exit=1
```
A top-of-file waiver no longer waives a distant line; the self-test pins it.
