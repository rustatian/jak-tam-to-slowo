import SwiftUI

/// The colors of the screens after sign-in. Each color has a light value and a dark value and follows the appearance of the phone.
enum Theme {
    /// The background of each screen.
    static let ground = Color(light: 0xF3F5FA, dark: 0x151B2B)
    /// List rows, cards and fields.
    static let surface = Color(light: 0xFFFFFF, dark: 0x202940)
    /// The tint and the primary button.
    static let accent = Color(light: 0x3D5AFE, dark: 0x8C9BFF)
    /// The text on the primary button.
    static let onAccent = Color(light: 0xFFFFFF, dark: 0x121830)
    /// The border of a card and of a field.
    static let line = Color(light: 0xDDE3EE, dark: 0x344161)
    /// The colors of a grade and of the strip. They are for borders, fills and symbols. Text stays primary or secondary.
    static let good = Color(light: 0x22B567, dark: 0x45D088)
    static let almost = Color(light: 0xE8A317, dark: 0xF5C04F)
    static let miss = Color(light: 0xDF3B3B, dark: 0xFF7878)
    /// A due card in the strip.
    static let waiting = Color(light: 0xC3CCDD, dark: 0x424E73)
    /// A due card in the strip with more misses than correct answers.
    static let heavy = Color(light: 0xE07A7A, dark: 0xC26472)

    /// Gamified accent colors for streaks, XP, idioms, grammar, and podium medals.
    static let flame = Color(light: 0xFF6B1A, dark: 0xFF8840)
    static let gold = Color(light: 0xF0A202, dark: 0xFFD166)
    static let silver = Color(light: 0x8D99AE, dark: 0xB8C4D9)
    static let bronze = Color(light: 0xC67D3B, dark: 0xE09B5C)
    static let idiom = Color(light: 0x7C4DFF, dark: 0xB388FF)
    static let grammar = Color(light: 0x009688, dark: 0x4DD0C4)

    static let heroGradient = LinearGradient(
        colors: [Color(light: 0x3D5AFE, dark: 0x4E68F5), Color(light: 0x7C4DFF, dark: 0x7A52F5)],
        startPoint: .topLeading,
        endPoint: .bottomTrailing
    )

    static let idiomGradient = LinearGradient(
        colors: [Color(light: 0x6A38F5, dark: 0x6E42EB), Color(light: 0xA23CF5, dark: 0x9C44E8)],
        startPoint: .topLeading,
        endPoint: .bottomTrailing
    )

    static let grammarGradient = LinearGradient(
        colors: [Color(light: 0x00897B, dark: 0x007E72), Color(light: 0x1E9E5A, dark: 0x1A8F52)],
        startPoint: .topLeading,
        endPoint: .bottomTrailing
    )

    static let flameGradient = LinearGradient(
        colors: [Color(light: 0xE84E1B, dark: 0xE85A24), Color(light: 0xF57C00, dark: 0xE67E17)],
        startPoint: .topLeading,
        endPoint: .bottomTrailing
    )

    static let victoryGradient = LinearGradient(
        colors: [Color(light: 0x1D9F5B, dark: 0x1A8F52), Color(light: 0x00897B, dark: 0x00796B)],
        startPoint: .topLeading,
        endPoint: .bottomTrailing
    )

    static let goldGradient = LinearGradient(
        colors: [gold, flame],
        startPoint: .leading,
        endPoint: .trailing
    )

    static let avatarPalette: [Color] = [
        accent, idiom, grammar, flame, good, gold,
    ]
}

private extension Color {
    /// A color from two RGB values in the form 0xRRGGBB.
    init(light: UInt32, dark: UInt32) {
        self.init(uiColor: UIColor { traits in
            let hex = traits.userInterfaceStyle == .dark ? dark : light
            return UIColor(red: CGFloat(hex >> 16 & 0xFF) / 255, green: CGFloat(hex >> 8 & 0xFF) / 255, blue: CGFloat(hex & 0xFF) / 255, alpha: 1)
        })
    }
}

/// Color mood for the playful ambient background behind each section of the app.
enum BackgroundMood {
    case study
    case words
    case add
    case races
    case group
    case neutral

    fileprivate var topOrb: Color {
        switch self {
        case .study: Theme.accent
        case .words: Theme.idiom
        case .add: Theme.grammar
        case .races: Theme.flame
        case .group: Theme.accent
        case .neutral: Theme.accent
        }
    }

    fileprivate var midOrb: Color {
        switch self {
        case .study: Theme.gold
        case .words: Theme.accent
        case .add: Theme.idiom
        case .races: Theme.gold
        case .group: Theme.good
        case .neutral: Theme.idiom
        }
    }

    fileprivate var bottomOrb: Color {
        switch self {
        case .study: Theme.good
        case .words: Theme.grammar
        case .add: Theme.gold
        case .races: Theme.accent
        case .group: Theme.flame
        case .neutral: Theme.grammar
        }
    }

    fileprivate var glyphs: [String] {
        switch self {
        case .study: ["Ł", "Ж", "Ą", "Ś", "Я", "Ó"]
        case .words: ["Ł", "Ś", "Ź", "Я", "Ę", "Ж"]
        case .add: ["✦", "Ł", "Ж", "Ó", "★", "Ą"]
        case .races: ["★", "Ł", "Ж", "✦", "Ś", "Я"]
        case .group: ["Ł", "Ж", "Ś", "Я", "Ó", "✦"]
        case .neutral: ["Ł", "Ж", "Ą", "Ś", "Я", "Ó"]
        }
    }
}

/// Playful ambient backdrop with soft glowing color clouds, floating Polish/Russian letter tiles, and confetti sparkles.
struct PlayfulBackground: View {
    var mood: BackgroundMood = .study
    @Environment(\.colorScheme) private var colorScheme
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var floatPhase = false

    private struct TileSpec {
        let x: CGFloat
        let y: CGFloat
        let size: CGFloat
        let angle: Double
        let driftX: CGFloat
        let driftY: CGFloat
    }

    private struct ConfettiSpec {
        let x: CGFloat
        let y: CGFloat
        let width: CGFloat
        let height: CGFloat
        let angle: Double
        let isSparkle: Bool
        let colorIndex: Int
    }

    private static let tileSpecs: [TileSpec] = [
        TileSpec(x: 0.09, y: 0.11, size: 46, angle: -15, driftX: 4, driftY: -7),
        TileSpec(x: 0.91, y: 0.17, size: 42, angle: 14, driftX: -5, driftY: 6),
        TileSpec(x: 0.08, y: 0.48, size: 38, angle: 11, driftX: 5, driftY: 5),
        TileSpec(x: 0.92, y: 0.56, size: 44, angle: -13, driftX: -4, driftY: -6),
        TileSpec(x: 0.13, y: 0.84, size: 42, angle: -10, driftX: 4, driftY: -5),
        TileSpec(x: 0.88, y: 0.88, size: 48, angle: 16, driftX: -5, driftY: 6),
    ]

    private static let confettiSpecs: [ConfettiSpec] = [
        ConfettiSpec(x: 0.28, y: 0.08, width: 14, height: 14, angle: 12, isSparkle: true, colorIndex: 0),
        ConfettiSpec(x: 0.74, y: 0.10, width: 16, height: 7, angle: -24, isSparkle: false, colorIndex: 1),
        ConfettiSpec(x: 0.18, y: 0.30, width: 9, height: 9, angle: 0, isSparkle: false, colorIndex: 2),
        ConfettiSpec(x: 0.84, y: 0.36, width: 14, height: 14, angle: -15, isSparkle: true, colorIndex: 0),
        ConfettiSpec(x: 0.24, y: 0.67, width: 16, height: 7, angle: 28, isSparkle: false, colorIndex: 1),
        ConfettiSpec(x: 0.77, y: 0.72, width: 10, height: 10, angle: 0, isSparkle: false, colorIndex: 2),
        ConfettiSpec(x: 0.48, y: 0.93, width: 14, height: 14, angle: 8, isSparkle: true, colorIndex: 1),
        ConfettiSpec(x: 0.63, y: 0.26, width: 8, height: 8, angle: 0, isSparkle: false, colorIndex: 2),
    ]

    var body: some View {
        let isDark = colorScheme == .dark
        let palette = [mood.topOrb, mood.midOrb, mood.bottomOrb]
        GeometryReader { proxy in
            let w = proxy.size.width
            let h = proxy.size.height
            ZStack {
                LinearGradient(
                    colors: [
                        Theme.ground.mix(with: mood.topOrb, by: isDark ? 0.09 : 0.045),
                        Theme.ground,
                        Theme.ground.mix(with: mood.bottomOrb, by: isDark ? 0.08 : 0.04),
                    ],
                    startPoint: .topLeading,
                    endPoint: .bottomTrailing
                )

                // Soft glowing ambient color clouds.
                orb(color: mood.topOrb, opacity: isDark ? 0.24 : 0.17, radius: w * 0.72)
                    .position(
                        x: w * 0.14 + (floatPhase ? 14 : -10),
                        y: h * 0.08 + (floatPhase ? 10 : -8)
                    )

                orb(color: mood.midOrb, opacity: isDark ? 0.19 : 0.15, radius: w * 0.64)
                    .position(
                        x: w * 0.88 + (floatPhase ? -14 : 10),
                        y: h * 0.40 + (floatPhase ? -12 : 10)
                    )

                orb(color: mood.bottomOrb, opacity: isDark ? 0.20 : 0.15, radius: w * 0.68)
                    .position(
                        x: w * 0.22 + (floatPhase ? 12 : -12),
                        y: h * 0.86 + (floatPhase ? -10 : 12)
                    )

                // Subtle floating Polish/Russian sticker tiles around the margins.
                ForEach(Array(Self.tileSpecs.enumerated()), id: \.offset) { index, spec in
                    let glyph = mood.glyphs[index % mood.glyphs.count]
                    let accent = palette[index % palette.count]
                    floatingTile(glyph: glyph, size: spec.size, accent: accent, isDark: isDark)
                        .rotationEffect(.degrees(spec.angle + (floatPhase ? 3 : -3)))
                        .position(
                            x: w * spec.x + (floatPhase ? spec.driftX : -spec.driftX),
                            y: h * spec.y + (floatPhase ? spec.driftY : -spec.driftY)
                        )
                }

                // Playful geometric confetti & 4-point sparkles.
                ForEach(Array(Self.confettiSpecs.enumerated()), id: \.offset) { index, spec in
                    let accent = palette[spec.colorIndex % palette.count]
                    Group {
                        if spec.isSparkle {
                            Image(systemName: "sparkle")
                                .font(.system(size: spec.width, weight: .bold))
                                .foregroundStyle(accent.opacity(isDark ? 0.28 : 0.24))
                        } else {
                            Capsule()
                                .fill(accent.opacity(isDark ? 0.24 : 0.20))
                                .frame(width: spec.width, height: spec.height)
                        }
                    }
                    .rotationEffect(.degrees(spec.angle + (floatPhase ? 8 : -8)))
                    .scaleEffect(floatPhase ? 1.08 : 0.92)
                    .position(
                        x: w * spec.x,
                        y: h * spec.y + (floatPhase ? (index.isMultiple(of: 2) ? -4 : 4) : 0)
                    )
                }
            }
        }
        .ignoresSafeArea()
        .allowsHitTesting(false)
        .accessibilityHidden(true)
        .onAppear {
            guard !reduceMotion else { return }
            withAnimation(.easeInOut(duration: 6.5).repeatForever(autoreverses: true)) {
                floatPhase = true
            }
        }
    }

    private func orb(color: Color, opacity: Double, radius: CGFloat) -> some View {
        Circle()
            .fill(
                RadialGradient(
                    colors: [color.opacity(opacity), color.opacity(opacity * 0.35), .clear],
                    center: .center,
                    startRadius: 8,
                    endRadius: radius
                )
            )
            .frame(width: radius * 2, height: radius * 2)
    }

    private func floatingTile(glyph: String, size: CGFloat, accent: Color, isDark: Bool) -> some View {
        let shape = RoundedRectangle(cornerRadius: size * 0.28)
        return Text(verbatim: glyph)
            .font(.system(size: size * 0.48, weight: .black, design: .rounded))
            .foregroundStyle(accent.opacity(isDark ? 0.32 : 0.26))
            .frame(width: size, height: size)
            .background(
                Theme.surface.opacity(isDark ? 0.28 : 0.52),
                in: shape
            )
            .overlay {
                shape.strokeBorder(accent.opacity(isDark ? 0.22 : 0.18), lineWidth: 1.5)
            }
            .shadow(color: accent.opacity(isDark ? 0.10 : 0.07), radius: 4, y: 2)
    }
}

extension Components.Schemas.CardKind {
    var displayLabel: String {
        switch self {
        case .translation: "Słówko"
        case .idiom: "Idiom"
        case .grammar: "Gramatyka"
        }
    }

    var badgeColor: Color {
        switch self {
        case .translation: Theme.accent
        case .idiom: Theme.idiom
        case .grammar: Theme.grammar
        }
    }

    var systemImage: String {
        switch self {
        case .translation: "book.closed.fill"
        case .idiom: "quote.bubble.fill"
        case .grammar: "text.badge.checkmark"
        }
    }
}

/// A form with the playful ambient background behind it and the surface color behind each row.
struct ThemedForm<Content: View>: View {
    let mood: BackgroundMood
    @ViewBuilder let content: Content

    init(mood: BackgroundMood = .neutral, @ViewBuilder content: () -> Content) {
        self.mood = mood
        self.content = content()
    }

    var body: some View {
        Form {
            Group { content }.listRowBackground(Theme.surface)
        }
        .scrollContentBackground(.hidden)
        .background { PlayfulBackground(mood: mood) }
    }
}

/// A list with the playful ambient background behind it and the surface color behind each row.
struct ThemedList<Content: View>: View {
    let mood: BackgroundMood
    @ViewBuilder let content: Content

    init(mood: BackgroundMood = .neutral, @ViewBuilder content: () -> Content) {
        self.mood = mood
        self.content = content()
    }

    var body: some View {
        List {
            Group { content }.listRowBackground(Theme.surface)
        }
        .scrollContentBackground(.hidden)
        .background { PlayfulBackground(mood: mood) }
    }
}

/// The main action of a screen: a glossy 3D arcade face on a chunky lower lip with squishy bounce and haptic click.
struct PrimaryButtonStyle: ButtonStyle {
    var tint: Color = Theme.accent
    var gradient: LinearGradient? = nil

    func makeBody(configuration: Configuration) -> some View {
        Face(configuration: configuration, tint: tint, gradient: gradient)
    }

    /// A view, because a button style cannot read `isEnabled` from the environment.
    private struct Face: View {
        let configuration: Configuration
        let tint: Color
        let gradient: LinearGradient?
        @Environment(\.isEnabled) private var isEnabled
        @Environment(\.colorScheme) private var colorScheme

        var body: some View {
            let shape = RoundedRectangle(cornerRadius: 18)
            let edge: CGFloat = 6
            let pressed = configuration.isPressed
            let isLight = colorScheme == .light
            let faceGradient = gradient ?? LinearGradient(
                colors: isLight
                    ? [
                        tint.mix(with: .white, by: 0.08),
                        tint.mix(with: .black, by: 0.05),
                        tint.mix(with: .black, by: 0.14),
                    ]
                    : [
                        tint.mix(with: .white, by: 0.14),
                        tint,
                        tint.mix(with: .black, by: 0.06),
                    ],
                startPoint: .top,
                endPoint: .bottom
            )
            configuration.label
                .font(.headline.weight(.bold))
                .foregroundStyle(Theme.onAccent)
                .shadow(color: isLight ? .black.opacity(0.16) : .clear, radius: 1, y: 1)
                .padding(.horizontal, 18)
                .padding(.vertical, 8)
                .frame(maxWidth: .infinity, minHeight: 56)
                .background(faceGradient, in: shape)
                .overlay {
                    // Glossy candy top sheen.
                    VStack {
                        Capsule()
                            .fill(
                                LinearGradient(
                                    colors: [.white.opacity(0.36), .white.opacity(0.04)],
                                    startPoint: .top,
                                    endPoint: .bottom
                                )
                            )
                            .frame(height: 11)
                            .padding(.horizontal, 14)
                            .padding(.top, 5)
                        Spacer(minLength: 0)
                    }
                    .allowsHitTesting(false)
                }
                .overlay {
                    shape.strokeBorder(
                        LinearGradient(
                            colors: [.white.opacity(0.38), .white.opacity(0.06)],
                            startPoint: .top,
                            endPoint: .bottom
                        ),
                        lineWidth: 1.5
                    )
                }
                .offset(y: pressed ? edge : 0)
                .scaleEffect(x: pressed ? 1.016 : 1, y: pressed ? 0.968 : 1, anchor: .bottom)
                .background {
                    shape
                        .fill(tint.mix(with: .black, by: 0.34))
                        .offset(y: edge)
                        .shadow(
                            color: isEnabled ? tint.opacity(pressed ? 0.10 : 0.28) : .clear,
                            radius: pressed ? 2 : 9,
                            y: pressed ? 2 : 5
                        )
                }
                .padding(.bottom, edge)
                // One layer, so the label keeps its contrast on the face when the button is not active.
                .compositingGroup()
                .opacity(isEnabled ? 1 : 0.45)
                .animation(.spring(response: 0.22, dampingFraction: 0.56), value: pressed)
                .sensoryFeedback(.impact(flexibility: .soft, intensity: 0.75), trigger: pressed) { _, isNowPressed in
                    isNowPressed
                }
                .contentShape(shape)
        }
    }
}

/// Playful 3D tactile secondary button that pairs underneath `PrimaryButtonStyle`.
struct SecondaryButtonStyle: ButtonStyle {
    var tint: Color = Theme.accent
    var fullWidth: Bool = true

    func makeBody(configuration: Configuration) -> some View {
        Face(configuration: configuration, tint: tint, fullWidth: fullWidth)
    }

    private struct Face: View {
        let configuration: Configuration
        let tint: Color
        let fullWidth: Bool
        @Environment(\.isEnabled) private var isEnabled

        var body: some View {
            let shape = RoundedRectangle(cornerRadius: 16)
            let edge: CGFloat = 4
            let pressed = configuration.isPressed
            let border = tint.opacity(0.45)
            let lip = tint.mix(with: Theme.line, by: 0.42).mix(with: .black, by: 0.14)
            configuration.label
                .font(.subheadline.weight(.bold))
                .foregroundStyle(tint)
                .padding(.horizontal, 16)
                .padding(.vertical, 8)
                .frame(maxWidth: fullWidth ? .infinity : nil, minHeight: 48)
                .background(
                    LinearGradient(
                        colors: [Theme.surface.mix(with: tint, by: 0.05), Theme.surface],
                        startPoint: .top,
                        endPoint: .bottom
                    ),
                    in: shape
                )
                .overlay {
                    shape.strokeBorder(border, lineWidth: 2)
                }
                .offset(y: pressed ? edge : 0)
                .scaleEffect(x: pressed ? 1.012 : 1, y: pressed ? 0.975 : 1, anchor: .bottom)
                .background {
                    shape
                        .fill(lip)
                        .offset(y: edge)
                }
                .padding(.bottom, edge)
                .compositingGroup()
                .opacity(isEnabled ? 1 : 0.45)
                .animation(.spring(response: 0.22, dampingFraction: 0.58), value: pressed)
                .sensoryFeedback(.impact(flexibility: .soft, intensity: 0.55), trigger: pressed) { _, isNowPressed in
                    isNowPressed
                }
                .contentShape(shape)
        }
    }
}

/// Chunky 3D tactile pill button for mode switchers and quick preset pickers.
struct TactilePillButtonStyle: ButtonStyle {
    var isSelected: Bool = false
    var tint: Color = Theme.accent
    var cornerRadius: CGFloat = 14
    var fullWidth: Bool = false

    func makeBody(configuration: Configuration) -> some View {
        Face(
            configuration: configuration,
            isSelected: isSelected,
            tint: tint,
            cornerRadius: cornerRadius,
            fullWidth: fullWidth
        )
    }

    private struct Face: View {
        let configuration: Configuration
        let isSelected: Bool
        let tint: Color
        let cornerRadius: CGFloat
        let fullWidth: Bool
        @Environment(\.isEnabled) private var isEnabled
        @Environment(\.colorScheme) private var colorScheme

        var body: some View {
            let shape = RoundedRectangle(cornerRadius: cornerRadius)
            let edge: CGFloat = 3
            let pressed = configuration.isPressed
            let isLight = colorScheme == .light
            configuration.label
                .font(.subheadline.weight(.bold))
                .foregroundStyle(isSelected ? Theme.onAccent : .primary)
                .shadow(color: isSelected && isLight ? .black.opacity(0.14) : .clear, radius: 1, y: 1)
                .padding(.horizontal, 12)
                .padding(.vertical, 9)
                .frame(maxWidth: fullWidth ? .infinity : nil, minHeight: 40)
                .background(faceFill(isLight: isLight), in: shape)
                .overlay {
                    if isSelected {
                        VStack {
                            Capsule()
                                .fill(.white.opacity(0.30))
                                .frame(height: 6)
                                .padding(.horizontal, 10)
                                .padding(.top, 3)
                            Spacer(minLength: 0)
                        }
                        .allowsHitTesting(false)
                    }
                }
                .overlay {
                    shape.strokeBorder(
                        isSelected ? .white.opacity(0.28) : Theme.line,
                        lineWidth: 1.5
                    )
                }
                .offset(y: pressed ? edge : 0)
                .scaleEffect(x: pressed ? 1.02 : 1, y: pressed ? 0.96 : 1, anchor: .bottom)
                .background {
                    shape
                        .fill(isSelected ? tint.mix(with: .black, by: 0.34) : Theme.line.mix(with: .black, by: 0.18))
                        .offset(y: edge)
                }
                .padding(.bottom, edge)
                .compositingGroup()
                .opacity(isEnabled ? 1 : 0.45)
                .animation(.spring(response: 0.2, dampingFraction: 0.56), value: pressed)
                .animation(.spring(response: 0.25, dampingFraction: 0.7), value: isSelected)
                .sensoryFeedback(.impact(flexibility: .soft, intensity: 0.55), trigger: pressed) { _, isNowPressed in
                    isNowPressed
                }
                .contentShape(shape)
        }

        private func faceFill(isLight: Bool) -> LinearGradient {
            if isSelected {
                LinearGradient(
                    colors: isLight
                        ? [tint.mix(with: .white, by: 0.08), tint.mix(with: .black, by: 0.10)]
                        : [tint.mix(with: .white, by: 0.14), tint],
                    startPoint: .top,
                    endPoint: .bottom
                )
            } else {
                LinearGradient(
                    colors: [Theme.surface, Theme.surface],
                    startPoint: .top,
                    endPoint: .bottom
                )
            }
        }
    }
}

/// A short label in a tinted capsule, for the kind of a card or a grammar label.
struct Chip: View {
    let text: String
    let color: Color
    let systemImage: String?

    init(_ text: String, color: Color = Theme.accent, systemImage: String? = nil) {
        self.text = text
        self.color = color
        self.systemImage = systemImage
    }

    var body: some View {
        HStack(spacing: 4) {
            if let systemImage {
                Image(systemName: systemImage)
                    .font(.caption2.bold())
                    .foregroundStyle(color)
            }
            // The text stays primary for reliable contrast in light and dark appearance.
            Text(verbatim: text)
                .font(.caption.bold())
        }
        .padding(.horizontal, 9)
        .padding(.vertical, 4)
        .background(color.opacity(0.14), in: Capsule())
        .overlay { Capsule().strokeBorder(color.opacity(0.24), lineWidth: 1) }
    }
}

/// Deterministic colorful initials circle for group members and race participants.
struct AvatarBadge: View {
    let name: String
    var size: CGFloat = 32
    var isLeader: Bool = false

    var body: some View {
        ZStack(alignment: .topTrailing) {
            Circle()
                .fill(
                    LinearGradient(
                        colors: [baseColor.mix(with: .white, by: 0.14), baseColor],
                        startPoint: .topLeading,
                        endPoint: .bottomTrailing
                    )
                )
                .frame(width: size, height: size)
                .overlay {
                    Text(verbatim: initials)
                        .font(.system(size: size * 0.42, weight: .bold, design: .rounded))
                        .foregroundStyle(.white)
                }
            if isLeader {
                Image(systemName: "crown.fill")
                    .font(.system(size: max(10, size * 0.34)))
                    .foregroundStyle(Theme.gold)
                    .shadow(color: .black.opacity(0.25), radius: 1, y: 1)
                    .offset(x: 4, y: -5)
            }
        }
        .accessibilityHidden(true)
    }

    private var initials: String {
        let trimmed = name.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let first = trimmed.first else { return "?" }
        return String(first).uppercased()
    }

    private var baseColor: Color {
        let hash = name.unicodeScalars.reduce(0) { ($0 &* 31) &+ Int($1.value) }
        return Theme.avatarPalette[abs(hash) % Theme.avatarPalette.count]
    }
}

/// Smooth circular ring used for the daily learning goal.
struct ProgressRingView: View {
    let progress: Double
    var lineWidth: CGFloat = 5
    var gradient: LinearGradient = Theme.heroGradient

    var body: some View {
        ZStack {
            Circle()
                .stroke(Theme.line.opacity(0.7), lineWidth: lineWidth)
            Circle()
                .trim(from: 0, to: min(1, max(0, progress)))
                .stroke(gradient, style: StrokeStyle(lineWidth: lineWidth, lineCap: .round))
                .rotationEffect(.degrees(-90))
                .animation(.spring(duration: 0.55, bounce: 0.25), value: progress)
        }
    }
}

/// Lightweight radial confetti burst triggered on milestones, finished queues, and race wins.
struct CelebrationBurstView: View {
    let trigger: Int
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var animating = false

    private struct Particle {
        let angle: Double
        let distance: CGFloat
        let size: CGFloat
        let color: Color
        let isCircle: Bool
    }

    private static let particles: [Particle] = {
        let colors: [Color] = [Theme.gold, Theme.flame, Theme.good, Theme.accent, Theme.idiom, Theme.grammar]
        return (0..<18).map { index in
            let angle = (Double(index) / 18.0) * 2.0 * .pi + (index.isMultiple(of: 2) ? 0.12 : -0.08)
            let distance: CGFloat = index.isMultiple(of: 3) ? 104 : (index.isMultiple(of: 2) ? 78 : 92)
            let size: CGFloat = index.isMultiple(of: 2) ? 8 : 6
            return Particle(
                angle: angle,
                distance: distance,
                size: size,
                color: colors[index % colors.count],
                isCircle: index.isMultiple(of: 3)
            )
        }
    }()

    var body: some View {
        ZStack {
            if !reduceMotion && trigger > 0 {
                ForEach(Array(Self.particles.enumerated()), id: \.offset) { index, particle in
                    Group {
                        if particle.isCircle {
                            Circle().fill(particle.color)
                        } else {
                            RoundedRectangle(cornerRadius: 2).fill(particle.color)
                        }
                    }
                    .frame(width: particle.size, height: particle.isCircle ? particle.size : particle.size * 1.6)
                    .rotationEffect(.degrees(animating ? Double(index * 47) : 0))
                    .offset(
                        x: animating ? cos(particle.angle) * particle.distance : 0,
                        y: animating ? sin(particle.angle) * particle.distance : 0
                    )
                    .scaleEffect(animating ? 0.35 : 1.15)
                    .opacity(animating ? 0 : 1)
                }
            }
        }
        .allowsHitTesting(false)
        .accessibilityHidden(true)
        .onChange(of: trigger) { _, newValue in
            guard newValue > 0, !reduceMotion else { return }
            animating = false
            withAnimation(.easeOut(duration: 0.85)) {
                animating = true
            }
        }
        .onAppear {
            guard trigger > 0, !reduceMotion else { return }
            animating = false
            withAnimation(.easeOut(duration: 0.9)) {
                animating = true
            }
        }
    }
}

/// Horizontal shake effect for wrong answers.
struct ShakeEffect: GeometryEffect {
    var shakes: CGFloat

    var animatableData: CGFloat {
        get { shakes }
        set { shakes = newValue }
    }

    func effectValue(size: CGSize) -> ProjectionTransform {
        let translation = sin(shakes * .pi * 2) * 8
        return ProjectionTransform(CGAffineTransform(translationX: translation, y: 0))
    }
}

/// Pulsing live indicator dot for active group races.
struct LiveDotView: View {
    var color: Color = Theme.good
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var pulse = false

    var body: some View {
        ZStack {
            if !reduceMotion {
                Circle()
                    .fill(color.opacity(pulse ? 0 : 0.45))
                    .frame(width: 14, height: 14)
                    .scaleEffect(pulse ? 1.35 : 0.65)
            }
            Circle()
                .fill(color)
                .frame(width: 7, height: 7)
        }
        .frame(width: 14, height: 14)
        .accessibilityHidden(true)
        .onAppear {
            guard !reduceMotion else { return }
            withAnimation(.easeOut(duration: 1.25).repeatForever(autoreverses: false)) {
                pulse = true
            }
        }
    }
}

/// Gold, silver, or bronze rank medal for race podium positions (1...3).
struct MedalBadge: View {
    let rank: Int

    var body: some View {
        let color = medalColor
        ZStack {
            Circle()
                .fill(
                    LinearGradient(
                        colors: [color.mix(with: .white, by: 0.18), color],
                        startPoint: .topLeading,
                        endPoint: .bottomTrailing
                    )
                )
            Text(verbatim: "\(rank)")
                .font(.system(size: 11, weight: .heavy, design: .rounded).monospacedDigit())
                .foregroundStyle(.white)
        }
        .frame(width: 22, height: 22)
        .accessibilityLabel("Miejsce \(rank)")
    }

    private var medalColor: Color {
        switch rank {
        case 1: Theme.gold
        case 2: Theme.silver
        case 3: Theme.bronze
        default: Theme.waiting
        }
    }
}

/// Reusable bold gradient hero banner used across Słówka, Dodaj, Zawody, and Grupa.
struct HeroBannerCard<Trailing: View>: View {
    let systemImage: String
    let title: LocalizedStringKey
    let subtitle: LocalizedStringKey
    let gradient: LinearGradient
    let edgeColor: Color
    @ViewBuilder let trailing: Trailing

    init(
        systemImage: String,
        title: LocalizedStringKey,
        subtitle: LocalizedStringKey,
        gradient: LinearGradient = Theme.heroGradient,
        edgeColor: Color = Theme.accent,
        @ViewBuilder trailing: () -> Trailing = { EmptyView() }
    ) {
        self.systemImage = systemImage
        self.title = title
        self.subtitle = subtitle
        self.gradient = gradient
        self.edgeColor = edgeColor
        self.trailing = trailing()
    }

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: 20)
        HStack(spacing: 14) {
            ZStack {
                Circle()
                    .fill(.white.opacity(0.2))
                    .frame(width: 48, height: 48)
                Image(systemName: systemImage)
                    .font(.title3.bold())
                    .foregroundStyle(.white)
            }
            .accessibilityHidden(true)

            VStack(alignment: .leading, spacing: 3) {
                Text(title)
                    .font(.headline)
                    .foregroundStyle(.white)
                Text(subtitle)
                    .font(.footnote.weight(.medium))
                    .foregroundStyle(.white.opacity(0.9))
                    .fixedSize(horizontal: false, vertical: true)
            }

            Spacer(minLength: 4)
            trailing
        }
        .padding(16)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(gradient, in: shape)
        .background {
            shape.fill(edgeColor.mix(with: .black, by: 0.32)).offset(y: 5)
        }
        .padding(.bottom, 5)
    }
}

extension View {
    /// Fills the available space and puts the playful ambient background behind the view, also under the safe areas.
    func groundBackground(mood: BackgroundMood = .study) -> some View {
        frame(maxWidth: .infinity, maxHeight: .infinity)
            .background { PlayfulBackground(mood: mood) }
    }

    /// A card: the surface color with a border and a darker lower edge.
    func cardStyle(border: Color = Theme.line) -> some View {
        let shape = RoundedRectangle(cornerRadius: 24)
        let edge: CGFloat = 6
        return padding(20)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(Theme.surface, in: shape)
            .overlay { shape.strokeBorder(border, lineWidth: 2) }
            .background { shape.fill(border.mix(with: .black, by: 0.2)).offset(y: edge) }
            .padding(.bottom, edge)
    }

    /// For a button that is the only row of its section: the primary style, with no row background and no row insets.
    func primaryButtonRow(tint: Color = Theme.accent, gradient: LinearGradient? = nil) -> some View {
        buttonStyle(PrimaryButtonStyle(tint: tint, gradient: gradient))
            .padding(.vertical, 2)
            .listRowInsets(EdgeInsets())
            .listRowBackground(Color.clear)
    }

    /// For a standalone secondary tactile button row inside a form or list.
    func secondaryButtonRow(tint: Color = Theme.accent) -> some View {
        buttonStyle(SecondaryButtonStyle(tint: tint))
            .padding(.vertical, 2)
            .listRowInsets(EdgeInsets())
            .listRowBackground(Color.clear)
    }
}
