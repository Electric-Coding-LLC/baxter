import Foundation

func decodeBaxterConfig(from text: String) -> BaxterConfig {
    var config = BaxterConfig.default
    var section = ""
    var collectingArrayKey: String?
    var arrayBuffer = ""

    for rawLine in text.components(separatedBy: .newlines) {
        let trimmed = rawLine.trimmingCharacters(in: .whitespacesAndNewlines)

        if let currentArrayKey = collectingArrayKey {
            arrayBuffer += "\n" + rawLine
            if hasRootArrayClosingBracket(in: rawLine) {
                let values = parseQuotedArray(from: arrayBuffer)
                switch currentArrayKey {
                case "backup_roots":
                    config.backupRoots = values
                case "exclude_paths":
                    config.excludePaths = values
                case "exclude_globs":
                    config.excludeGlobs = values
                default:
                    break
                }
                collectingArrayKey = nil
            }
            continue
        }

        if trimmed.isEmpty || trimmed.hasPrefix("#") {
            continue
        }

        if trimmed.hasPrefix("["), let end = trimmed.firstIndex(of: "]") {
            section = trimmed[trimmed.index(after: trimmed.startIndex)..<end]
                .trimmingCharacters(in: .whitespaces)
            if section == "retention" {
                config.retentionLines.append(rawLine)
            }
            continue
        }

        if section == "retention" || (section.isEmpty && isRootRetentionSetting(trimmed)) {
            config.retentionLines.append(rawLine)
            continue
        }

        if section.isEmpty, let arrayKey = parseRootArrayKey(from: rawLine) {
            guard let equalsIndex = rawLine.firstIndex(of: "=") else { continue }
            let rhs = String(rawLine[rawLine.index(after: equalsIndex)...])
            arrayBuffer = rhs
            if hasRootArrayClosingBracket(in: rhs) {
                let values = parseQuotedArray(from: arrayBuffer)
                switch arrayKey {
                case "backup_roots":
                    config.backupRoots = values
                case "exclude_paths":
                    config.excludePaths = values
                case "exclude_globs":
                    config.excludeGlobs = values
                default:
                    break
                }
            } else {
                collectingArrayKey = arrayKey
            }
            continue
        }

        if section == "verify", let (intKey, intValue) = parseIntegerAssignment(from: trimmed) {
            switch intKey {
            case "limit":
                config.verifyLimit = max(0, intValue)
            case "sample":
                config.verifySample = max(0, intValue)
            default:
                break
            }
            continue
        }

        guard let (key, value) = parseQuotedAssignment(from: trimmed) else {
            continue
        }

        switch (section, key) {
        case ("", "schedule"):
            config.schedule = BackupSchedule(rawValue: value) ?? .daily
        case ("", "daily_time"):
            config.dailyTime = value
        case ("", "weekly_day"):
            config.weeklyDay = WeekdayOption(rawValue: value.lowercased()) ?? .sunday
        case ("", "weekly_time"):
            config.weeklyTime = value
        case ("s3", "endpoint"):
            config.s3Endpoint = value
        case ("s3", "region"):
            config.s3Region = value
        case ("s3", "bucket"):
            config.s3Bucket = value
        case ("s3", "prefix"):
            config.s3Prefix = value
        case ("s3", "aws_profile"):
            config.s3AWSProfile = value
        case ("encryption", "keychain_service"):
            config.keychainService = value
        case ("encryption", "keychain_account"):
            config.keychainAccount = value
        case ("verify", "schedule"):
            config.verifySchedule = BackupSchedule(rawValue: value) ?? .manual
        case ("verify", "daily_time"):
            config.verifyDailyTime = value
        case ("verify", "weekly_day"):
            config.verifyWeeklyDay = WeekdayOption(rawValue: value.lowercased()) ?? .sunday
        case ("verify", "weekly_time"):
            config.verifyWeeklyTime = value
        case ("verify", "prefix"):
            config.verifyPrefix = value
        default:
            break
        }

    }

    if config.s3Prefix.isEmpty {
        config.s3Prefix = "baxter/"
    }
    if !config.s3Prefix.hasSuffix("/") {
        config.s3Prefix += "/"
    }
    if config.dailyTime.isEmpty {
        config.dailyTime = "09:00"
    }
    if config.weeklyTime.isEmpty {
        config.weeklyTime = "09:00"
    }
    if config.verifyDailyTime.isEmpty {
        config.verifyDailyTime = "09:00"
    }
    if config.verifyWeeklyTime.isEmpty {
        config.verifyWeeklyTime = "09:00"
    }

    return config
}

func encodeBaxterConfig(_ config: BaxterConfig) -> String {
    var lines: [String] = []
    lines.append("backup_roots = [")
    for root in config.backupRoots {
        lines.append("  \"\(escapeTomlString(root))\",")
    }
    lines.append("]")
    lines.append("")
    lines.append("exclude_paths = [")
    for path in config.excludePaths {
        lines.append("  \"\(escapeTomlString(path))\",")
    }
    lines.append("]")
    lines.append("")
    lines.append("exclude_globs = [")
    for glob in config.excludeGlobs {
        lines.append("  \"\(escapeTomlString(glob))\",")
    }
    lines.append("]")
    lines.append("")
    lines.append("schedule = \"\(config.schedule.rawValue)\"")
    lines.append("daily_time = \"\(escapeTomlString(config.dailyTime))\"")
    lines.append("weekly_day = \"\(config.weeklyDay.rawValue)\"")
    lines.append("weekly_time = \"\(escapeTomlString(config.weeklyTime))\"")
    lines.append("")
    if !config.retentionLines.isEmpty {
        lines.append(contentsOf: config.retentionLines)
        lines.append("")
    }
    lines.append("[s3]")
    lines.append("endpoint = \"\(escapeTomlString(config.s3Endpoint))\"")
    lines.append("region = \"\(escapeTomlString(config.s3Region))\"")
    lines.append("bucket = \"\(escapeTomlString(config.s3Bucket))\"")
    lines.append("prefix = \"\(escapeTomlString(config.s3Prefix))\"")
    lines.append("aws_profile = \"\(escapeTomlString(config.s3AWSProfile))\"")
    lines.append("")
    lines.append("[encryption]")
    lines.append("keychain_service = \"\(escapeTomlString(config.keychainService))\"")
    lines.append("keychain_account = \"\(escapeTomlString(config.keychainAccount))\"")
    lines.append("")
    lines.append("[verify]")
    lines.append("schedule = \"\(config.verifySchedule.rawValue)\"")
    lines.append("daily_time = \"\(escapeTomlString(config.verifyDailyTime))\"")
    lines.append("weekly_day = \"\(config.verifyWeeklyDay.rawValue)\"")
    lines.append("weekly_time = \"\(escapeTomlString(config.verifyWeeklyTime))\"")
    lines.append("prefix = \"\(escapeTomlString(config.verifyPrefix))\"")
    lines.append("limit = \(max(0, config.verifyLimit))")
    lines.append("sample = \(max(0, config.verifySample))")
    lines.append("")
    return lines.joined(separator: "\n")
}

private func isRootRetentionSetting(_ line: String) -> Bool {
    guard let equals = line.firstIndex(of: "=") else { return false }
    let key = line[..<equals].split(separator: ".", maxSplits: 1).first
    return key?.trimmingCharacters(in: .whitespaces) == "retention"
}

private func parseQuotedArray(from text: String) -> [String] {
    var values: [String] = []
    var iterator = text.makeIterator()

    while let character = iterator.next() {
        guard character == "\"" else { continue }
        var value = ""
        var escaped = false

        while let next = iterator.next() {
            if escaped {
                value.append(unescapeTomlCharacter(next))
                escaped = false
                continue
            }
            if next == "\\" {
                escaped = true
                continue
            }
            if next == "\"" {
                break
            }
            value.append(next)
        }
        values.append(value)
    }

    return values
}

private func parseRootArrayKey(from line: String) -> String? {
    guard let equalsIndex = line.firstIndex(of: "=") else {
        return nil
    }
    let key = line[..<equalsIndex].trimmingCharacters(in: .whitespacesAndNewlines)
    switch key {
    case "backup_roots", "exclude_paths", "exclude_globs":
        return key
    default:
        return nil
    }
}

private func hasRootArrayClosingBracket(in line: String) -> Bool {
    var inString = false
    var escaped = false

    for character in line {
        if inString {
            if escaped {
                escaped = false
                continue
            }
            if character == "\\" {
                escaped = true
                continue
            }
            if character == "\"" {
                inString = false
            }
            continue
        }

        if character == "\"" {
            inString = true
            continue
        }
        if character == "#" {
            break
        }
        if character == "]" {
            return true
        }
    }
    return false
}

private func parseQuotedAssignment(from line: String) -> (String, String)? {
    guard let equalsIndex = line.firstIndex(of: "=") else { return nil }

    let key = line[..<equalsIndex].trimmingCharacters(in: .whitespacesAndNewlines)
    let valuePart = line[line.index(after: equalsIndex)...].trimmingCharacters(in: .whitespacesAndNewlines)

    guard valuePart.first == "\"" else { return nil }

    var value = ""
    var escaped = false
    var index = valuePart.index(after: valuePart.startIndex)

    while index < valuePart.endIndex {
        let character = valuePart[index]
        if escaped {
            value.append(unescapeTomlCharacter(character))
            escaped = false
        } else if character == "\\" {
            escaped = true
        } else if character == "\"" {
            return (key, value)
        } else {
            value.append(character)
        }
        index = valuePart.index(after: index)
    }

    return nil
}

private func parseIntegerAssignment(from line: String) -> (String, Int)? {
    guard let equalsIndex = line.firstIndex(of: "=") else { return nil }
    let key = line[..<equalsIndex].trimmingCharacters(in: .whitespacesAndNewlines)
    let valuePart = line[line.index(after: equalsIndex)...]
        .trimmingCharacters(in: .whitespacesAndNewlines)
    guard let value = Int(valuePart) else { return nil }
    return (key, value)
}

private func unescapeTomlCharacter(_ character: Character) -> Character {
    switch character {
    case "n":
        return "\n"
    case "t":
        return "\t"
    case "r":
        return "\r"
    case "\"":
        return "\""
    case "\\":
        return "\\"
    default:
        return character
    }
}

private func escapeTomlString(_ value: String) -> String {
    var escaped = value.replacingOccurrences(of: "\\", with: "\\\\")
    escaped = escaped.replacingOccurrences(of: "\"", with: "\\\"")
    escaped = escaped.replacingOccurrences(of: "\n", with: "\\n")
    return escaped
}
