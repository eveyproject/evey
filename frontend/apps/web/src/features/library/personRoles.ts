export const PERSON_ROLE_KEYS: Record<string, string> = {
  PERSON_TYPE_ACTOR: "media.person.actor",
  PERSON_TYPE_DIRECTOR: "media.person.director",
  PERSON_TYPE_WRITER: "media.person.writer",
  PERSON_TYPE_PRODUCER: "media.person.producer",
  PERSON_TYPE_COMPOSER: "media.person.composer",
  PERSON_TYPE_GUEST_STAR: "media.person.guestStar",
};

/**
 * What a credit adds to the person's type: a character, or a finer job. A crew
 * member's role often only repeats the type in English, which says nothing.
 */
export function creditDetail(person: { type?: string; role?: string }): string {
  const role = person.role?.trim() ?? "";
  const type = person.type?.replace("PERSON_TYPE_", "").replaceAll("_", " ").toLowerCase();
  return role.toLowerCase() === type ? "" : role;
}
