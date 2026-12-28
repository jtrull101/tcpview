# The pinned classic theme renders navigation as md-nav__link anchors. Zensical
# checks Markdown links, anchors and assets but accepts missing menu entries
# and unresolved extensionless references. Read one docs path per line.

# Resolve a page URL without following paths outside the generated site.
function resolve(page, link,    count, components, i, path) {
    if (link ~ /^\//) page = ""
    count = split(page link, components, "/")
    for (i = 1; i <= count; i++) {
        if (components[i] == "" || components[i] == ".") continue
        if (components[i] == "..") {
            if (path == "") return "../"
            sub(/[^/]+\/$/, "", path)
        } else {
            path = path components[i] "/"
        }
    }
    return path
}

# Inspect all anchors, including several on the same line of article text.
function inspect(line,    tag, link, target) {
    while (match(line, /<a [^>]*href="[^"]*"[^>]*>/)) {
        tag = substr(line, RSTART, RLENGTH)
        line = substr(line, RSTART + RLENGTH)
        link = tag
        sub(/^.*href="/, "", link)
        sub(/".*/, "", link)
        if (link ~ /^(#|[a-zA-Z][a-zA-Z0-9+.-]*:|\/\/)/) continue
        sub(/[?#].*/, "", link)
        target = resolve(page, link)
        if (tag ~ /class="md-nav__link[ "]/) links[target]++
        if (link !~ /\.[^./]+$/ && !(target in pages)) {
            print file ": unresolved page " link
            failed = 1
        }
    }
}

{
    sub(/^docs\//, "")
    if (!sub(/\.md$/, "")) next
    sub(/(^|\/)index$/, "")
    if ($0 != "") $0 = $0 "/"
    pages[$0]++
}

END {
    if (!("" in pages)) {
        print "Missing docs/index.md"
        exit 1
    }
    for (page in pages) {
        file = "site/" page "index.html"
        while ((status = getline line < file) > 0) inspect(line)
        close(file)
        if (status < 0) {
            print "Cannot read " file
            failed = 1
        }
        for (dest in pages) {
            if (pages[dest] != 1 || links[dest] != 1) {
                printf "%s: navigation to /%s has %d source pages and %d links\n", file, dest, pages[dest], links[dest]
                failed = 1
            }
        }
        for (dest in links) {
            if (!(dest in pages)) {
                print file ": missing navigation target " dest
                failed = 1
            }
            delete links[dest]
        }
    }
    if (failed) exit 1
}
