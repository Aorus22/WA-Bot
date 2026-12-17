-- Trigger: Sticker
-- Pattern: ^!sticker.*
-- Priority: 0

-- ==========================================
-- WHATSAPP STICKER BOT
-- Bitmap text renderer (no drawtext/libass/font dependency)
-- ==========================================

-- ==========================================
-- 1. CONFIGURATION
-- ==========================================

local PACK_NAME = "YOUR_BOT_NUMBER"
local AUTHOR = "YOUR_BOT_NAME"

local STICKER_SIZE = 512
local DEFAULT_DURATION = 7

-- ==========================================
-- 2. GENERAL HELPERS
-- ==========================================

local function clamp(value, minimum, maximum)
    return math.max(minimum, math.min(maximum, value))
end

local function get_arg(content, name)
    local source = " " .. (content or "")

    local double_quoted =
        source:match("%s" .. name .. '%s*=%s*"([^"]*)"')

    if double_quoted ~= nil then
        return double_quoted
    end

    local single_quoted =
        source:match("%s" .. name .. "%s*=%s*'([^']*)'")

    if single_quoted ~= nil then
        return single_quoted
    end

    local unquoted =
        source:match("%s" .. name .. "%s*=%s*([^%s]+)")

    if unquoted ~= nil then
        return unquoted
    end

    return nil
end

local function has_flag(content, flag)
    for word in (content or ""):gmatch("%S+") do
        if word == flag then
            return true
        end
    end

    return false
end

local function get_number_arg(
    content,
    name,
    default_value,
    minimum,
    maximum
)
    local raw_value = get_arg(content, name)

    if raw_value == nil or raw_value == "" then
        return default_value
    end

    local value = tonumber(raw_value)

    if value == nil then
        return default_value
    end

    return clamp(value, minimum, maximum)
end

local function cleanup(files)
    for _, filename in ipairs(files) do
        if filename and storage_exists(filename) then
            storage_delete(filename)
        end
    end
end

local function visible_length(text)
    if utf8 and utf8.len then
        local ok, length = pcall(utf8.len, text)

        if ok and length then
            return length
        end
    end

    return #text
end

local function split_long_word(word, maximum)
    local parts = {}
    local position = 1

    while position <= #word do
        table.insert(
            parts,
            word:sub(position, position + maximum - 1)
        )

        position = position + maximum
    end

    return parts
end

local function wrap_text(text, max_chars)
    local output = {}

    for paragraph in (text .. "\n"):gmatch("(.-)\n") do
        if paragraph == "" then
            table.insert(output, "")
        else
            local current_line = ""

            for word in paragraph:gmatch("%S+") do
                local words = { word }

                if visible_length(word) > max_chars then
                    words = split_long_word(word, max_chars)
                end

                for _, part in ipairs(words) do
                    local candidate

                    if current_line == "" then
                        candidate = part
                    else
                        candidate = current_line .. " " .. part
                    end

                    if current_line ~= "" and
                       visible_length(candidate) > max_chars then

                        table.insert(output, current_line)
                        current_line = part
                    else
                        current_line = candidate
                    end
                end
            end

            if current_line ~= "" then
                table.insert(output, current_line)
            end
        end
    end

    return table.concat(output, "\n")
end

local function split_lines(text)
    local lines = {}

    for line in (text .. "\n"):gmatch("(.-)\n") do
        table.insert(lines, line)
    end

    if #lines == 0 then
        table.insert(lines, "")
    end

    return lines
end

-- ==========================================
-- 3. ARGUMENT PARSING
-- ==========================================

local function parse_args(content)
    content = content or ""

    local args = {
        fps = get_number_arg(content, "fps", 15, 1, 30),
        quality = get_number_arg(content, "quality", 80, 1, 100),

        -- Bitmap font height target. Renderer converts this into
        -- an integer pixel scale automatically.
        font_size = get_number_arg(content, "fontsize", 49, 14, 112),

        margin = get_number_arg(content, "margin", 24, 0, 128),
        wrap = get_number_arg(content, "wrap", 16, 4, 80),
        outline = get_number_arg(content, "outline", 3, 0, 10),

        nocrop = has_flag(content, "nocrop"),
        box = has_flag(content, "box"),
        no_wrap = has_flag(content, "nowrap"),
        lossless = has_flag(content, "lossless"),
        audio = has_flag(content, "audio"),
        audio_source = (get_arg(content, "%-%-audio%-source") or get_arg(content, "audio%-source") or "external"):lower(),

        position = (get_arg(content, "pos") or "auto"):lower(),
        x = get_arg(content, "x"),
        y = get_arg(content, "y"),

        start = get_arg(content, "start"),
        end_time = get_arg(content, "end")
    }

    args.text =
        get_arg(content, "text") or
        get_arg(content, "caption")

    if args.text ~= nil then
        args.text = args.text:gsub("\\n", "\n")

        if args.text == "" then
            args.text = nil
        end
    end

    return args
end

-- ==========================================
-- 4. BUILT-IN 5x7 BITMAP FONT
-- ==========================================

-- Each glyph consists of 7 rows and 5 columns.
-- Lowercase input is converted to uppercase.
local FONT = {
    [" "] = {
        "00000", "00000", "00000", "00000",
        "00000", "00000", "00000"
    },
    ["A"] = {
        "01110", "10001", "10001", "11111",
        "10001", "10001", "10001"
    },
    ["B"] = {
        "11110", "10001", "10001", "11110",
        "10001", "10001", "11110"
    },
    ["C"] = {
        "01111", "10000", "10000", "10000",
        "10000", "10000", "01111"
    },
    ["D"] = {
        "11110", "10001", "10001", "10001",
        "10001", "10001", "11110"
    },
    ["E"] = {
        "11111", "10000", "10000", "11110",
        "10000", "10000", "11111"
    },
    ["F"] = {
        "11111", "10000", "10000", "11110",
        "10000", "10000", "10000"
    },
    ["G"] = {
        "01111", "10000", "10000", "10111",
        "10001", "10001", "01111"
    },
    ["H"] = {
        "10001", "10001", "10001", "11111",
        "10001", "10001", "10001"
    },
    ["I"] = {
        "11111", "00100", "00100", "00100",
        "00100", "00100", "11111"
    },
    ["J"] = {
        "00111", "00010", "00010", "00010",
        "10010", "10010", "01100"
    },
    ["K"] = {
        "10001", "10010", "10100", "11000",
        "10100", "10010", "10001"
    },
    ["L"] = {
        "10000", "10000", "10000", "10000",
        "10000", "10000", "11111"
    },
    ["M"] = {
        "10001", "11011", "10101", "10101",
        "10001", "10001", "10001"
    },
    ["N"] = {
        "10001", "11001", "10101", "10011",
        "10001", "10001", "10001"
    },
    ["O"] = {
        "01110", "10001", "10001", "10001",
        "10001", "10001", "01110"
    },
    ["P"] = {
        "11110", "10001", "10001", "11110",
        "10000", "10000", "10000"
    },
    ["Q"] = {
        "01110", "10001", "10001", "10001",
        "10101", "10010", "01101"
    },
    ["R"] = {
        "11110", "10001", "10001", "11110",
        "10100", "10010", "10001"
    },
    ["S"] = {
        "01111", "10000", "10000", "01110",
        "00001", "00001", "11110"
    },
    ["T"] = {
        "11111", "00100", "00100", "00100",
        "00100", "00100", "00100"
    },
    ["U"] = {
        "10001", "10001", "10001", "10001",
        "10001", "10001", "01110"
    },
    ["V"] = {
        "10001", "10001", "10001", "10001",
        "10001", "01010", "00100"
    },
    ["W"] = {
        "10001", "10001", "10001", "10101",
        "10101", "10101", "01010"
    },
    ["X"] = {
        "10001", "10001", "01010", "00100",
        "01010", "10001", "10001"
    },
    ["Y"] = {
        "10001", "10001", "01010", "00100",
        "00100", "00100", "00100"
    },
    ["Z"] = {
        "11111", "00001", "00010", "00100",
        "01000", "10000", "11111"
    },
    ["0"] = {
        "01110", "10001", "10011", "10101",
        "11001", "10001", "01110"
    },
    ["1"] = {
        "00100", "01100", "00100", "00100",
        "00100", "00100", "01110"
    },
    ["2"] = {
        "01110", "10001", "00001", "00010",
        "00100", "01000", "11111"
    },
    ["3"] = {
        "11110", "00001", "00001", "01110",
        "00001", "00001", "11110"
    },
    ["4"] = {
        "00010", "00110", "01010", "10010",
        "11111", "00010", "00010"
    },
    ["5"] = {
        "11111", "10000", "10000", "11110",
        "00001", "00001", "11110"
    },
    ["6"] = {
        "01110", "10000", "10000", "11110",
        "10001", "10001", "01110"
    },
    ["7"] = {
        "11111", "00001", "00010", "00100",
        "01000", "01000", "01000"
    },
    ["8"] = {
        "01110", "10001", "10001", "01110",
        "10001", "10001", "01110"
    },
    ["9"] = {
        "01110", "10001", "10001", "01111",
        "00001", "00001", "01110"
    },
    ["!"] = {
        "00100", "00100", "00100", "00100",
        "00100", "00000", "00100"
    },
    ["?"] = {
        "01110", "10001", "00001", "00010",
        "00100", "00000", "00100"
    },
    ["."] = {
        "00000", "00000", "00000", "00000",
        "00000", "00110", "00110"
    },
    [","] = {
        "00000", "00000", "00000", "00000",
        "00110", "00110", "00100"
    },
    [":"] = {
        "00000", "00110", "00110", "00000",
        "00110", "00110", "00000"
    },
    [";"] = {
        "00000", "00110", "00110", "00000",
        "00110", "00110", "00100"
    },
    ["-"] = {
        "00000", "00000", "00000", "11111",
        "00000", "00000", "00000"
    },
    ["_"] = {
        "00000", "00000", "00000", "00000",
        "00000", "00000", "11111"
    },
    ["+"] = {
        "00000", "00100", "00100", "11111",
        "00100", "00100", "00000"
    },
    ["="] = {
        "00000", "00000", "11111", "00000",
        "11111", "00000", "00000"
    },
    ["/"] = {
        "00001", "00010", "00100", "01000",
        "10000", "00000", "00000"
    },
    ["\\"] = {
        "10000", "01000", "00100", "00010",
        "00001", "00000", "00000"
    },
    ["("] = {
        "00010", "00100", "01000", "01000",
        "01000", "00100", "00010"
    },
    [")"] = {
        "01000", "00100", "00010", "00010",
        "00010", "00100", "01000"
    },
    ["["] = {
        "01110", "01000", "01000", "01000",
        "01000", "01000", "01110"
    },
    ["]"] = {
        "01110", "00010", "00010", "00010",
        "00010", "00010", "01110"
    },
    ["'"] = {
        "00100", "00100", "00000", "00000",
        "00000", "00000", "00000"
    },
    ['"'] = {
        "01010", "01010", "00000", "00000",
        "00000", "00000", "00000"
    },
    ["#"] = {
        "01010", "11111", "01010", "01010",
        "11111", "01010", "00000"
    },
    ["@"] = {
        "01110", "10001", "10111", "10101",
        "10111", "10000", "01110"
    }
}

local function get_glyph(character)
    local upper = string.upper(character)

    return FONT[upper] or FONT["?"]
end

-- ==========================================
-- 5. BITMAP TEXT RENDERER
-- ==========================================

local function parse_position_coordinate(value, available)
    if value == nil then
        return nil
    end

    local percentage =
        value:match("^(%-?%d+%.?%d*)%%$")

    if percentage ~= nil then
        local number = tonumber(percentage)

        if number ~= nil then
            return math.floor(
                available *
                clamp(number, 0, 100) /
                100 +
                0.5
            )
        end
    end

    local number = tonumber(value)

    if number ~= nil then
        return math.floor(number + 0.5)
    end

    return nil
end

local function measure_text(lines, scale)
    local character_width = 5 * scale
    local character_spacing = scale
    local line_height = 7 * scale
    local line_spacing = 2 * scale

    local width = 0

    for _, line in ipairs(lines) do
        local count = #line
        local line_width = 0

        if count > 0 then
            line_width =
                count * character_width +
                (count - 1) * character_spacing
        end

        width = math.max(width, line_width)
    end

    local height =
        #lines * line_height +
        math.max(#lines - 1, 0) * line_spacing

    return {
        width = width,
        height = height,
        character_width = character_width,
        character_spacing = character_spacing,
        line_height = line_height,
        line_spacing = line_spacing
    }
end

local function resolve_bitmap_position(
    args,
    block_width,
    block_height
)
    local margin = args.margin
    local max_x = math.max(0, STICKER_SIZE - block_width)
    local max_y = math.max(0, STICKER_SIZE - block_height)

    local positions = {
        ["auto"] = {
            x = math.floor(max_x / 2),
            y = max_y - margin
        },
        ["top-left"] = {
            x = margin,
            y = margin
        },
        ["top"] = {
            x = math.floor(max_x / 2),
            y = margin
        },
        ["top-right"] = {
            x = max_x - margin,
            y = margin
        },
        ["left"] = {
            x = margin,
            y = math.floor(max_y / 2)
        },
        ["center"] = {
            x = math.floor(max_x / 2),
            y = math.floor(max_y / 2)
        },
        ["right"] = {
            x = max_x - margin,
            y = math.floor(max_y / 2)
        },
        ["bottom-left"] = {
            x = margin,
            y = max_y - margin
        },
        ["bottom"] = {
            x = math.floor(max_x / 2),
            y = max_y - margin
        },
        ["bottom-right"] = {
            x = max_x - margin,
            y = max_y - margin
        }
    }

    local selected =
        positions[args.position] or
        positions.auto

    local custom_x =
        parse_position_coordinate(args.x, max_x)

    local custom_y =
        parse_position_coordinate(args.y, max_y)

    local x = custom_x or selected.x
    local y = custom_y or selected.y

    return
        clamp(x, 0, max_x),
        clamp(y, 0, max_y)
end

local function make_bitmap_overlay(args, rendered_text)
    local lines = split_lines(rendered_text)

    -- 5x7 font: target font size divided by seven gives scale.
    local scale = clamp(
        math.floor(args.font_size / 7 + 0.5),
        1,
        16
    )

    local maximum_width =
        STICKER_SIZE - 2 * args.margin

    local maximum_height =
        STICKER_SIZE - 2 * args.margin

    local metrics = measure_text(lines, scale)

    -- Automatically shrink until all text fits.
    while scale > 1 and
          (metrics.width > maximum_width or
           metrics.height > maximum_height) do

        scale = scale - 1
        metrics = measure_text(lines, scale)
    end

    local outline = clamp(args.outline, 0, 10)
    local box_padding = math.max(4, scale)

    local block_width = metrics.width
    local block_height = metrics.height

    local x, y = resolve_bitmap_position(
        args,
        block_width,
        block_height
    )

    -- Sparse pixel canvas:
    -- 1 = semi-transparent box
    -- 2 = opaque black outline
    -- 3 = opaque white text
    local canvas = {}

    local function set_pixel(px, py, value)
        if px < 0 or py < 0 or
           px >= STICKER_SIZE or
           py >= STICKER_SIZE then
            return
        end

        local index =
            py * STICKER_SIZE + px + 1

        local current = canvas[index] or 0

        if value > current then
            canvas[index] = value
        end
    end

    local function fill_rect(
        left,
        top,
        right,
        bottom,
        value
    )
        left = clamp(math.floor(left), 0, STICKER_SIZE - 1)
        top = clamp(math.floor(top), 0, STICKER_SIZE - 1)
        right = clamp(math.floor(right), 0, STICKER_SIZE - 1)
        bottom = clamp(math.floor(bottom), 0, STICKER_SIZE - 1)

        for py = top, bottom do
            for px = left, right do
                set_pixel(px, py, value)
            end
        end
    end

    if args.box then
        fill_rect(
            x - box_padding,
            y - box_padding,
            x + block_width - 1 + box_padding,
            y + block_height - 1 + box_padding,
            1
        )
    end

    -- First pass: outline.
    if outline > 0 then
        for line_index, line in ipairs(lines) do
            local line_width = 0

            if #line > 0 then
                line_width =
                    #line * metrics.character_width +
                    (#line - 1) *
                    metrics.character_spacing
            end

            local line_x =
                x + math.floor(
                    (block_width - line_width) / 2
                )

            local line_y =
                y +
                (line_index - 1) *
                (metrics.line_height +
                 metrics.line_spacing)

            for character_index = 1, #line do
                local character =
                    line:sub(
                        character_index,
                        character_index
                    )

                local glyph = get_glyph(character)

                local glyph_x =
                    line_x +
                    (character_index - 1) *
                    (metrics.character_width +
                     metrics.character_spacing)

                for row = 1, 7 do
                    local pattern = glyph[row]

                    for column = 1, 5 do
                        if pattern:sub(column, column) == "1" then
                            local pixel_x =
                                glyph_x +
                                (column - 1) * scale

                            local pixel_y =
                                line_y +
                                (row - 1) * scale

                            fill_rect(
                                pixel_x - outline,
                                pixel_y - outline,
                                pixel_x + scale - 1 + outline,
                                pixel_y + scale - 1 + outline,
                                2
                            )
                        end
                    end
                end
            end
        end
    end

    -- Second pass: white glyphs.
    for line_index, line in ipairs(lines) do
        local line_width = 0

        if #line > 0 then
            line_width =
                #line * metrics.character_width +
                (#line - 1) *
                metrics.character_spacing
        end

        local line_x =
            x + math.floor(
                (block_width - line_width) / 2
            )

        local line_y =
            y +
            (line_index - 1) *
            (metrics.line_height +
             metrics.line_spacing)

        for character_index = 1, #line do
            local character =
                line:sub(
                    character_index,
                    character_index
                )

            local glyph = get_glyph(character)

            local glyph_x =
                line_x +
                (character_index - 1) *
                (metrics.character_width +
                 metrics.character_spacing)

            for row = 1, 7 do
                local pattern = glyph[row]

                for column = 1, 5 do
                    if pattern:sub(column, column) == "1" then
                        local pixel_x =
                            glyph_x +
                            (column - 1) * scale

                        local pixel_y =
                            line_y +
                            (row - 1) * scale

                        fill_rect(
                            pixel_x,
                            pixel_y,
                            pixel_x + scale - 1,
                            pixel_y + scale - 1,
                            3
                        )
                    end
                end
            end
        end
    end

    local transparent =
        string.char(0, 0, 0, 0)

    local box_pixel =
        string.char(0, 0, 0, 120)

    local outline_pixel =
        string.char(0, 0, 0, 255)

    local text_pixel =
        string.char(255, 255, 255, 255)

    local pixel_values = {
        [0] = transparent,
        [1] = box_pixel,
        [2] = outline_pixel,
        [3] = text_pixel
    }

    local output = {
        "P7\n",
        "WIDTH 512\n",
        "HEIGHT 512\n",
        "DEPTH 4\n",
        "MAXVAL 255\n",
        "TUPLTYPE RGB_ALPHA\n",
        "ENDHDR\n"
    }

    for py = 0, STICKER_SIZE - 1 do
        local row = {}

        for px = 0, STICKER_SIZE - 1 do
            local index =
                py * STICKER_SIZE + px + 1

            local value = canvas[index] or 0

            row[#row + 1] =
                pixel_values[value]
        end

        output[#output + 1] =
            table.concat(row)
    end

    return table.concat(output)
end

-- ==========================================
-- 6. DOWNLOAD
-- ==========================================

local function smart_download(url, filename)
    local low_url = url:lower()
    local path_only =
        low_url:match("^([^?#]+)") or low_url

    if low_url:find("instagram.com", 1, true) or
       low_url:find("instagr.am", 1, true) then

        print("[LUA] Method 1: Instagram downloader")

        local direct_url, instagram_error =
            get_instagram_url(url)

        if direct_url ~= nil then
            local response =
                fetch_to_file(direct_url, filename)

            if response and response.status == 200 then
                return true
            end
        end

        print(
            "[LUA] Instagram failed: " ..
            tostring(instagram_error or "unknown")
        )
    end

    if path_only:find("%.mp4$") or
       path_only:find("%.webm$") or
       path_only:find("%.mov$") or
       path_only:find("%.gif$") or
       path_only:find("%.webp$") or
       path_only:find("%.jpg$") or
       path_only:find("%.jpeg$") or
       path_only:find("%.png$") then

        print("[LUA] Method 2: direct download")

        local response =
            fetch_to_file(url, filename)

        if response and response.status == 200 then
            return true
        end
    end

    print("[LUA] Method 3: yt-dlp")

    local _, yt_error = yt_dlp({
        "-o", filename,
        "--no-playlist",
        "--no-check-certificate",
        url
    })

    if storage_exists(filename) then
        return true
    end

    print(
        "[LUA] yt-dlp failed: " ..
        tostring(yt_error or "no output")
    )

    print("[LUA] Method 4: gallery-dl")

    gallery_dl({
        "-f", filename,
        url
    })

    return storage_exists(filename)
end

-- ==========================================
-- 7. FFMPEG
-- ==========================================

local function build_base_filter(
    args,
    is_animated,
    use_premultiply
)
    local filters = {}

    if is_animated then
        table.insert(
            filters,
            "fps=" .. tostring(args.fps)
        )
    end

    table.insert(filters, "format=rgba")

    if use_premultiply then
        table.insert(
            filters,
            "premultiply=inplace=1"
        )
    end

    if args.nocrop then
        table.insert(
            filters,
            "scale=512:512:" ..
            "force_original_aspect_ratio=decrease:" ..
            "flags=lanczos"
        )

        table.insert(
            filters,
            "pad=512:512:" ..
            "(ow-iw)/2:(oh-ih)/2:" ..
            "color=black@0"
        )
    else
        table.insert(
            filters,
            "crop=min(iw\\,ih):min(iw\\,ih)"
        )

        table.insert(
            filters,
            "scale=512:512:flags=lanczos"
        )
    end

    if use_premultiply then
        table.insert(
            filters,
            "unpremultiply=inplace=1"
        )
    end

    table.insert(filters, "setsar=1")
    table.insert(filters, "format=rgba")

    return table.concat(filters, ",")
end

local function build_ffmpeg_command(
    input_path,
    overlay_path,
    output_path,
    args,
    is_animated,
    use_premultiply
)
    local command = {
        "-i", input_path
    }

    if overlay_path ~= nil then
        table.insert(command, "-i")
        table.insert(command, overlay_path)
    end

    if is_animated then
        if args.start ~= nil then
            table.insert(command, "-ss")
            table.insert(command, args.start)
        end

        if args.end_time ~= nil then
            table.insert(command, "-to")
            table.insert(command, args.end_time)
        else
            table.insert(command, "-t")
            table.insert(
                command,
                tostring(DEFAULT_DURATION)
            )
        end
    else
        table.insert(command, "-frames:v")
        table.insert(command, "1")
    end

    local base_filter =
        build_base_filter(
            args,
            is_animated,
            use_premultiply
        )

    if overlay_path ~= nil then
        local complex_filter =
            "[0:v]" .. base_filter .. "[base];" ..
            "[1:v]format=rgba[text];" ..
            "[base][text]" ..
            "overlay=0:0:" ..
            "eof_action=repeat:" ..
            "repeatlast=1:" ..
            "shortest=0," ..
            "format=yuva420p[out]"

        table.insert(command, "-filter_complex")
        table.insert(command, complex_filter)

        table.insert(command, "-map")
        table.insert(command, "[out]")
    else
        table.insert(command, "-vf")
        table.insert(
            command,
            base_filter .. ",format=yuva420p"
        )
    end

    table.insert(command, "-c:v")
    table.insert(command, "libwebp")

    table.insert(command, "-pix_fmt")
    table.insert(command, "yuva420p")

    table.insert(command, "-quality")
    table.insert(command, tostring(args.quality))

    table.insert(command, "-compression_level")
    table.insert(command, "6")

    if args.lossless then
        table.insert(command, "-lossless")
        table.insert(command, "1")
    end

    table.insert(command, "-loop")
    table.insert(command, "0")

    table.insert(command, "-an")
    table.insert(command, "-y")
    table.insert(command, output_path)

    return command
end

local function run_conversion_attempt(
    input_path,
    overlay_path,
    output_name,
    args,
    is_animated,
    use_premultiply
)
    local command =
        build_ffmpeg_command(
            input_path,
            overlay_path,
            storage_path(output_name),
            args,
            is_animated,
            use_premultiply
        )

    local _, ffmpeg_error = ffmpeg(command)

    if ffmpeg_error ~= nil then
        return ffmpeg_error
    end

    if not storage_exists(output_name) then
        return
            "FFmpeg selesai tetapi file output tidak ditemukan"
    end

    return nil
end

local function convert_to_sticker(
    input_path,
    overlay_path,
    output_name,
    args,
    is_animated
)
    -- First attempt: alpha-safe premultiplied resize.
    local first_error =
        run_conversion_attempt(
            input_path,
            overlay_path,
            output_name,
            args,
            is_animated,
            true
        )

    if first_error == nil then
        return nil
    end

    print(
        "[LUA] Premultiply pipeline failed; " ..
        "retrying without premultiply: " ..
        tostring(first_error)
    )

    if storage_exists(output_name) then
        storage_delete(output_name)
    end

    return run_conversion_attempt(
        input_path,
        overlay_path,
        output_name,
        args,
        is_animated,
        false
    )
end

-- ==========================================
-- 8. MAIN LOGIC
-- ==========================================

local function main()
    local content = msg.content or ""

    if not msg.is_media and
       not content:find("https?://") then

        send_text(
            msg.chat_id,
            "Silakan kirim media atau link dengan caption !sticker\n\n" ..
            "Contoh:\n" ..
            "!sticker\n" ..
            '!sticker text="Halo dunia"\n' ..
            '!sticker text="Halo dunia" pos=top\n' ..
            '!sticker text="Halo dunia" x=50% y=80%\n' ..
            '!sticker text="Halo dunia" box nocrop\n' ..
            "!sticker audio (kirim audio/VN/link di pesan berikutnya)\n" ..
            "!sticker audio --audio-source=video (pakai suara video)"
        )

        return
    end

    send_text(
        msg.chat_id,
        "⏳ Sedang memproses media kamu, mohon tunggu sebentar..."
    )

    local input_name =
        "raw_" .. msg.id

    local output_name =
        "sticker_" .. msg.id .. ".webp"

    local muxed_name =
        "sticker_muxed_" .. msg.id .. ".webp"

    local metadata_name =
        "meta_" .. msg.id .. ".exif"

    local overlay_name =
        "text_overlay_" .. msg.id .. ".pam"

    -- ------------------------------------------
    -- Step 1: Download
    -- ------------------------------------------

    print("[LUA] Stage 1: downloading")

    local success = false

    if msg.is_media then
        local downloaded =
            download_media(input_name)

        print(
            "[LUA] download_media returned: " ..
            tostring(downloaded)
        )

        if downloaded ~= nil then
            success = true
        end
    else
        local url =
            content:match("(https?://%S+)")

        if url ~= nil then
            success =
                smart_download(url, input_name)
        end
    end

    local input_path =
        storage_path(input_name)

    if not success or
       not storage_exists(input_name) then

        print(
            "[LUA] Download success: " ..
            tostring(success)
        )
        print("[LUA] Input path: " .. input_path)

        send_text(
            msg.chat_id,
            "❌ Gagal mendownload media atau file tidak ditemukan."
        )

        return
    end

    print("[LUA] Stage 2: download completed")
    print("[LUA] Input path: " .. input_path)

    -- ------------------------------------------
    -- Step 2: Parse and inspect
    -- ------------------------------------------

    local args = parse_args(content)

    local mime =
        get_mime_type(input_name)

    if mime == nil then
        mime = ""
    end

    mime = tostring(mime):lower()

    local is_animated =
        mime:find("video", 1, true) ~= nil or
        mime:find("gif", 1, true) ~= nil

    print("[LUA] MIME: " .. mime)
    print(
        "[LUA] Animated: " ..
        tostring(is_animated)
    )

    -- ------------------------------------------
    -- Step 3: Generate text overlay in Lua
    -- ------------------------------------------

    local overlay_path = nil

    if args.text ~= nil then
        local rendered_text

        if args.no_wrap then
            rendered_text = args.text
        else
            rendered_text =
                wrap_text(args.text, args.wrap)
        end

        print(
            "[LUA] Rendering bitmap text: " ..
            rendered_text
        )

        local overlay_data =
            make_bitmap_overlay(
                args,
                rendered_text
            )

        storage_save(
            overlay_name,
            overlay_data
        )

        if not storage_exists(overlay_name) then
            send_text(
                msg.chat_id,
                "❌ Gagal membuat bitmap overlay teks."
            )

            cleanup({
                input_name,
                overlay_name
            })

            return
        end

        overlay_path =
            storage_path(overlay_name)

        print(
            "[LUA] Overlay path: " ..
            overlay_path
        )
    end

    -- ------------------------------------------
    -- Step 4: Convert
    -- ------------------------------------------

    print("[LUA] Stage 3: starting FFmpeg")

    local ffmpeg_error =
        convert_to_sticker(
            input_path,
            overlay_path,
            output_name,
            args,
            is_animated
        )

    if ffmpeg_error ~= nil then
        print(
            "[LUA] FFmpeg error: " ..
            tostring(ffmpeg_error)
        )

        send_text(
            msg.chat_id,
            "❌ FFmpeg gagal:\n" ..
            tostring(ffmpeg_error)
        )

        cleanup({
            input_name,
            output_name,
            muxed_name,
            metadata_name,
            overlay_name
        })

        return
    end

    print("[LUA] Stage 4: conversion completed")

    -- ------------------------------------------
    -- Step 5: EXIF metadata
    -- ------------------------------------------

    local exif_data =
        whatsapp_exif(PACK_NAME, AUTHOR)

    storage_save(
        metadata_name,
        exif_data
    )

    local _, mux_error = webpmux({
        "-set",
        "exif",
        storage_path(metadata_name),
        "-o",
        storage_path(muxed_name),
        storage_path(output_name)
    })

    local final_output =
        output_name

    if storage_exists(muxed_name) then
        final_output = muxed_name
        print("[LUA] EXIF successfully added")
    else
        print(
            "[LUA] webpmux failed; " ..
            "using original WebP: " ..
            tostring(mux_error or "unknown")
        )
    end

    -- ------------------------------------------
    -- Step 6: Send
    -- ------------------------------------------

    print(
        "[LUA] Stage 5: sending " ..
        final_output
    )

    if args.audio then
        if args.audio_source == "video" then
            local probe = ffprobe_json({
                "-v", "error",
                "-select_streams", "a",
                "-show_entries", "stream=codec_type",
                "-of", "json",
                input_path
            })
            if not probe or not probe.streams or #probe.streams == 0 then
                send_text(msg.chat_id, "Video ini tidak memiliki track audio.")
                cleanup({ input_name, metadata_name, overlay_name })
                return
            end
            local audio_out = "sticker_audio_" .. msg.id .. ".ogg"
            local audio_cmd = { "-y", "-i", input_path }
            if args.start ~= nil then
                table.insert(audio_cmd, "-ss")
                table.insert(audio_cmd, args.start)
            end
            if args.end_time ~= nil then
                table.insert(audio_cmd, "-to")
                table.insert(audio_cmd, args.end_time)
            else
                table.insert(audio_cmd, "-t")
                table.insert(audio_cmd, tostring(DEFAULT_DURATION))
            end
            table.insert(audio_cmd, "-vn")
            table.insert(audio_cmd, "-c:a")
            table.insert(audio_cmd, "libopus")
            table.insert(audio_cmd, "-b:a")
            table.insert(audio_cmd, "64k")
            table.insert(audio_cmd, "-ac")
            table.insert(audio_cmd, "1")
            table.insert(audio_cmd, "-ar")
            table.insert(audio_cmd, "48000")
            table.insert(audio_cmd, storage_path(audio_out))
            local _, aerr = ffmpeg(audio_cmd)
            if aerr ~= nil then
                send_text(msg.chat_id, "Gagal ekstrak audio: " .. tostring(aerr))
                cleanup({ input_name, metadata_name, overlay_name, audio_out })
                return
            end
            local send_error = send_sticker(msg.chat_id, final_output, audio_out)
            if send_error then
                send_text(msg.chat_id, "Gagal mengirim audio sticker:\n" .. tostring(send_error))
            end
            cleanup({ input_name, metadata_name, overlay_name })
            print("[LUA] Stage 6: finished (audio-source=video)")
            return
        else
            local state_key = "bot_state:" .. msg.chat_id .. ":" .. msg.sender
            local payload = json_encode({
                stage = "awaiting_audio_sticker_voice",
                webp_path = final_output,
                created_at = msg.timestamp
            })
            local rerr = redis_set(state_key, payload, 180)
            if rerr then
                send_text(msg.chat_id, "Gagal simpan state ke Redis: " .. tostring(rerr))
                cleanup({ input_name, metadata_name, overlay_name })
                return
            end
            send_text(msg.chat_id, "Visual siap. Sekarang kirim file audio, voice note, atau link audio (maks 3 menit). Ketik !cancel untuk batal.")
            cleanup({ input_name, metadata_name, overlay_name })
            print("[LUA] Stage 6: awaiting external audio in Redis")
            return
        end
    end

    local send_error =
        send_sticker(
            msg.chat_id,
            final_output
        )

    print(
        "[LUA] send_sticker returned: " ..
        tostring(send_error)
    )

    if send_error then
        send_text(
            msg.chat_id,
            "❌ Gagal mengirim sticker:\n" ..
            tostring(send_error)
        )
    end

    -- Output WebP sengaja tidak langsung dihapus karena
    -- proses pengiriman runtime bisa asynchronous.
    cleanup({
        input_name,
        metadata_name,
        overlay_name
    })

    print("[LUA] Stage 6: finished")
end

-- ==========================================
-- 9. ERROR HANDLER
-- ==========================================

local function error_handler(error_message)
    local message =
        tostring(error_message)

    if debug and debug.traceback then
        message =
            message .. "\n" ..
            debug.traceback()
    end

    return message
end

local ok, runtime_error =
    xpcall(main, error_handler)

if not ok then
    print(
        "[LUA] Runtime error: " ..
        tostring(runtime_error)
    )

    send_text(
        msg.chat_id,
        "❌ Internal Lua error:\n" ..
        tostring(runtime_error)
    )
end






















-- -- ==========================================
-- -- 1. CONFIGURATION & HELPERS
-- -- ==========================================

-- local PACK_NAME = "YOUR_BOT_NUMBER"
-- local AUTHOR = "YOUR_BOT_NAME"

-- -- Parsing parameter (nocrop, fps=15, quality=80, start=00:01, dll)
-- local function parse_args(content)
--     local args = { fps = 15, quality = 80, nocrop = false }

--     for word in content:gmatch("%S+") do
--         if word == "nocrop" then
--             args.nocrop = true
--         elseif word:find("start=") then
--             args.start = word:match("start=(.*)")
--         elseif word:find("end=") then
--             args.end_time = word:match("end=(.*)")
--         elseif word:find("fps=") then
--             args.fps = tonumber(word:match("fps=(%d+)"))
--         elseif word:find("quality=") then
--             args.quality = tonumber(word:match("quality=(%d+)"))
--         end
--     end

--     return args
-- end

-- -- Logika Download yang sangat tangguh
-- local function smart_download(url, filename)
--     local lowUrl = url:lower()

--     -- A. Spesifik Instagram
--     if lowUrl:find("instagram.com") or lowUrl:find("instagr.am") then
--         print("[LUA] Method 1: Trying Instagram Library...")
--         local directUrl, errIg = get_instagram_url(url)

--         if directUrl then
--             local res = fetch_to_file(directUrl, filename)
--             if res and res.status == 200 then
--                 return true
--             end
--         end

--         print("[LUA] Method 1 failed: " .. (errIg or "unknown"))
--     end

--     -- B. Direct Link
--     if lowUrl:find("%.mp4$") or
--        lowUrl:find("%.gif$") or
--        lowUrl:find("%.jpg$") or
--        lowUrl:find("%.png$") then

--         print("[LUA] Method 2: Trying Direct Download...")
--         local res = fetch_to_file(url, filename)

--         if res and res.status == 200 then
--             return true
--         end
--     end

--     -- C. yt-dlp fallback
--     print("[LUA] Method 3: Trying yt-dlp...")
--     local out, errYt = yt_dlp({
--         "-o", filename,
--         "--no-playlist",
--         "--no-check-certificate",
--         url
--     })

--     if storage_exists(filename) then
--         return true
--     end

--     print("[LUA] Method 3 failed: " .. (errYt or "no output"))

--     -- D. gallery-dl last resort
--     print("[LUA] Method 4: Trying gallery-dl...")
--     gallery_dl({
--         "-f", filename,
--         url
--     })

--     if storage_exists(filename) then
--         return true
--     end

--     return false
-- end

-- -- ==========================================
-- -- 2. MAIN LOGIC
-- -- ==========================================

-- if msg.is_media or msg.content:find("http") then
--     send_text(msg.chat_id, "⏳ Sedang memproses media kamu, mohon tunggu sebentar...")

--     local input_name = "raw_" .. msg.id
--     local success = false

--     -- Step 1: Ambil Media
--     if msg.is_media then
--         local path = download_media(input_name)
--         if path then
--             success = true
--         end
--     else
--         local url = msg.content:match("(https?://%S+)")
--         if url then
--             success = smart_download(url, input_name)
--         end
--     end

--     if not success then
--         send_text(msg.chat_id, "❌ Gagal mendownload media. Pastikan link publik dan valid!")
--         return
--     end

--     -- Step 2: Identifikasi Tipe File
--     local args = parse_args(msg.content)
--     local output = "sticker_" .. msg.id .. ".webp"
--     local meta_file = "meta_" .. msg.id .. ".exif"
--     local mime = get_mime_type(input_name)
--     local is_animated = mime:find("video") ~= nil or mime:find("gif") ~= nil

--     -- Step 3: Bangun Filter FFmpeg
--     local vf = "scale=512:512:force_original_aspect_ratio=decrease," ..
--                "pad=512:512:(ow-iw)/2:(oh-ih)/2:color=#00000000"

--     if not args.nocrop then
--         vf = "crop=min(iw\\,ih):min(iw\\,ih),scale=512:512"
--     end

--     -- Step 4: Jalankan FFmpeg
--     local cmd = { "-i", storage_path(input_name) }

--     if is_animated then
--         if args.start then
--             table.insert(cmd, "-ss")
--             table.insert(cmd, args.start)
--         end

--         if args.end_time then
--             table.insert(cmd, "-to")
--             table.insert(cmd, args.end_time)
--         else
--             table.insert(cmd, "-t")
--             table.insert(cmd, "7")
--         end

--         vf = "fps=" .. args.fps .. "," .. vf
--     end

--     table.insert(cmd, "-vf")
--     table.insert(cmd, vf)
--     table.insert(cmd, "-vcodec")
--     table.insert(cmd, "libwebp")
--     table.insert(cmd, "-quality")
--     table.insert(cmd, tostring(args.quality))
--     table.insert(cmd, "-loop")
--     table.insert(cmd, "0")
--     table.insert(cmd, "-an")
--     table.insert(cmd, "-y")
--     table.insert(cmd, storage_path(output))

--     local _, errFfmpeg = ffmpeg(cmd)
--     if errFfmpeg then
--         print("[LUA] FFmpeg Error: " .. errFfmpeg)
--         send_text(msg.chat_id, "❌ Gagal mengonversi media ke sticker.")
--         storage_delete(input_name)
--         return
--     end

--     -- Step 5: Tambahkan Metadata EXIF
--     local exif_data = whatsapp_exif(PACK_NAME, AUTHOR)
--     storage_save(meta_file, exif_data)

--     webpmux({
--         "-set", "exif",
--         storage_path(meta_file),
--         storage_path(output),
--         "-o", storage_path(output)
--     })

--     -- Step 6: Kirim dan Bersihkan
--     local errSend = send_sticker(msg.chat_id, output)
--     if errSend then
--         send_text(msg.chat_id, "❌ Gagal mengirim sticker.")
--     end

--     storage_delete(input_name)
--     storage_delete(output)
--     storage_delete(meta_file)
-- else
--     send_text(msg.chat_id, "Silakan kirim media atau link dengan caption !sticker")
-- end
