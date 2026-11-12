#!/bin/bash

if [ "$#" -ne 2 ]; then
    echo "Usage: $0 <pattern> <filename>"
    exit 1
fi

grep -n "$1" "$2" | sed 's/:/|/' | awk -F'|' '{
    if (!($2 in line_num)) { line_num[$2] = $1 }
    count[$2]++
}
END {
    for (line in count) {
        printf "%d|%d occurrences (first line %d) %s\n", line_num[line], count[line], line_num[line], line
    }
}' | sort -n | cut -d'|' -f2-