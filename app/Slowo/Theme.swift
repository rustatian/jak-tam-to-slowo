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

/// A form with the ground color behind it and the surface color behind each row.
struct ThemedForm<Content: View>: View {
    @ViewBuilder let content: Content

    var body: some View {
        Form {
            Group { content }.listRowBackground(Theme.surface)
        }
        .scrollContentBackground(.hidden)
        .background(Theme.ground)
    }
}

/// A list with the ground color behind it and the surface color behind each row.
struct ThemedList<Content: View>: View {
    @ViewBuilder let content: Content

    var body: some View {
        List {
            Group { content }.listRowBackground(Theme.surface)
        }
        .scrollContentBackground(.hidden)
        .background(Theme.ground)
    }
}

/// The main action of a screen: a tactile face on a darker lower edge. A press moves the face down onto the edge.
struct PrimaryButtonStyle: ButtonStyle {
    var tint: Color = Theme.accent

    func makeBody(configuration: Configuration) -> some View {
        Face(configuration: configuration, tint: tint)
    }

    /// A view, because a button style cannot read `isEnabled` from the environment.
    private struct Face: View {
        let configuration: Configuration
        let tint: Color
        @Environment(\.isEnabled) private var isEnabled

        var body: some View {
            let shape = RoundedRectangle(cornerRadius: 16)
            let edge: CGFloat = 5
            configuration.label
                .font(.headline)
                .foregroundStyle(Theme.onAccent)
                .padding(.horizontal, 16)
                .padding(.vertical, 8)
                .frame(maxWidth: .infinity, minHeight: 56)
                .background(
                    LinearGradient(
                        colors: [tint.mix(with: .white, by: 0.08), tint],
                        startPoint: .top,
                        endPoint: .bottom
                    ),
                    in: shape
                )
                .overlay {
                    shape.strokeBorder(.white.opacity(0.18), lineWidth: 1)
                }
                .offset(y: configuration.isPressed ? edge : 0)
                .background { shape.fill(tint.mix(with: .black, by: 0.32)).offset(y: edge) }
                .padding(.bottom, edge)
                // One layer, so the label keeps its contrast on the face when the button is not active.
                .compositingGroup()
                .opacity(isEnabled ? 1 : 0.45)
                .animation(.spring(duration: 0.14), value: configuration.isPressed)
                .contentShape(shape)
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
    /// Fills the available space and puts the ground color behind the view, also under the safe areas.
    func groundBackground() -> some View {
        frame(maxWidth: .infinity, maxHeight: .infinity).background(Theme.ground)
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
    func primaryButtonRow(tint: Color = Theme.accent) -> some View {
        buttonStyle(PrimaryButtonStyle(tint: tint))
            .listRowInsets(EdgeInsets())
            .listRowBackground(Color.clear)
    }
}
